#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Blair Hamilton
# SPDX-License-Identifier: Apache-2.0
#
# End to end: localcloud, as localaws, runs a locally built AWS pack on this
# machine's Docker daemon and the AWS CLI uses it. CI's E2E job runs it with
# the pack and the gateway image built from localcloud-aws's main; run it by
# hand the same way:
#
#   test/e2e/aws.sh <localcloud binary> <pack binary> <gateway image> [port]
#
# It works in a scratch home (HOME and the XDG directories), so it reads and
# writes none of yours, links the pack as a dev override there, and stops
# what it started, even on failure. It needs docker and the AWS CLI.
set -euo pipefail

localcloud=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
pack=$(cd "$(dirname "$2")" && pwd)/$(basename "$2")
image=$3
port=${4:-4566}

work=$(mktemp -d)
# The daemon the current Docker context names, read before HOME moves (the
# context lives in ~/.docker); the context itself is left as it is.
DOCKER_HOST=${DOCKER_HOST:-$(docker context inspect --format '{{.Endpoints.docker.Host}}')}
export DOCKER_HOST
unset DOCKER_CONTEXT
export HOME="$work/home" XDG_CONFIG_HOME="$work/config" XDG_STATE_HOME="$work/state" XDG_DATA_HOME="$work/data" \
  XDG_CACHE_HOME="$work/cache"
mkdir -p "$HOME" "$work/bin" "$work/project"
# A dev override is refused in a frozen run, which CI otherwise is.
export CI=
ln -s "$localcloud" "$work/bin/localaws"
localaws=$work/bin/localaws
cd "$work/project"

cleanup() {
  "$localaws" stop >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT

step() { printf '\n== %s\n' "$*"; }

step "link the locally built pack"
"$localaws" plugin dev link localcloud-io/cloud/aws/pack "$pack"

cat >localcloud.yaml <<EOF
runtime: docker
clouds:
  aws:
    port: $port
    options:
      image: $image
EOF

step "start"
"$localaws" start
eval "$("$localaws" env)"
test "$AWS_ENDPOINT_URL" = "http://localhost:$port"

step "use it"
aws s3 mb s3://e2e-bucket
aws sqs create-queue --queue-name e2e >/dev/null
aws sqs send-message --queue-url "$AWS_ENDPOINT_URL/000000000000/e2e" --message-body hello >/dev/null
got=$(aws sqs receive-message --queue-url "$AWS_ENDPOINT_URL/000000000000/e2e" --query 'Messages[0].Body' --output text)
test "$got" = hello
test "$(aws sts get-caller-identity --query Arn --output text)" = "arn:aws:iam::000000000000:root"

step "status and services"
"$localaws" status | tee "$work/status"
grep -q '^s3 *true' "$work/status"
"$localaws" services >"$work/services"
grep -q '^dynamodb ' "$work/services"

step "disable and enable"
aws dynamodb create-table --table-name e2e --attribute-definitions AttributeName=id,AttributeType=S \
  --key-schema AttributeName=id,KeyType=HASH --billing-mode PAY_PER_REQUEST >/dev/null
"$localaws" disable dynamodb
if aws dynamodb list-tables >/dev/null 2>&1; then
  echo "dynamodb still answers after disable" >&2
  exit 1
fi
"$localaws" enable dynamodb
test "$(aws dynamodb list-tables --query 'length(TableNames)' --output text)" = 0
# The rest kept its state through both.
aws s3 ls | grep -q e2e-bucket

step "reset"
"$localaws" reset
test -z "$(aws s3 ls)"

step "logs and console"
"$localaws" logs -tail 5
test "$("$localaws" console)" = "http://localhost:$port"

step "stop"
"$localaws" stop
if "$localaws" status >/dev/null 2>&1; then
  echo "status succeeds after stop" >&2
  exit 1
fi
echo
echo "e2e: ok"
