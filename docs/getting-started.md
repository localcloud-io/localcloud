# Getting started

This walks through AWS on your machine with localcloud: install, start, use it from the AWS CLI, change what
runs, and stop. It takes a few minutes, most of them the first start.

You need docker (Docker Desktop, colima, Rancher Desktop or a plain daemon) and, for step 3, the AWS CLI.

## 1. Install

```sh
brew install localcloud-io/tap/localcloud
```

or, with Go:

```sh
go install github.com/localcloud-io/localcloud/cmd/localcloud@latest
ln -s localcloud "$(go env GOPATH)/bin/localaws"
```

`localaws` is `localcloud` with the AWS pack chosen: `localaws start` is `localcloud start aws`, and so on for
every command.

## 2. Start AWS

```sh
localaws start
```

```text
localaws: starting aws on kind cluster localcloud
localcloud: locked ghcr.io/localcloud-io/cloud/aws/pack 0.0.0
aws is running 14 services on kind cluster localcloud at http://localhost:4566
point its tools at it: eval "$(localaws env)"
```

The first start makes a one-node kind cluster named `localcloud`, with port 4566 on this machine mapped into it,
and ports 4510-4559 kept for real database, cache and Kafka engines (`localaws start -engines`; see
[Engines](reference/cli.md#engines), and its warning for the docker runtime).
It then fetches the AWS pack (the signed plugin `localcloud-io/cloud/aws/pack`, verified and pinned in
`~/.config/localcloud/localcloud.lock`), and the pack runs the AWS gateway in the cluster. Your kubeconfig is
not touched, and your current kube and docker contexts stay where they were.

No cluster wanted? `localaws start -runtime docker` runs the gateway as one container on your docker daemon.
Port 4566 taken? `localaws start -port 4567`.

## 3. Use it

```sh
eval "$(localaws env)"
aws s3 mb s3://my-bucket
aws sqs create-queue --queue-name jobs
aws sqs send-message --queue-url http://localhost:4566/000000000000/jobs --message-body hello
aws sqs receive-message --queue-url http://localhost:4566/000000000000/jobs --query 'Messages[0].Body' --output text
aws sts get-caller-identity --query Arn --output text
```

```text
make_bucket: my-bucket
{
    "QueueUrl": "http://localhost:4566/000000000000/jobs"
}
{
    "MD5OfMessageBody": "5d41402abc4b2a76b9719d911017c592",
    "MessageId": "..."
}
hello
arn:aws:iam::000000000000:root
```

`localaws env` prints `AWS_ENDPOINT_URL`, test credentials and the region; the gateway accepts any credentials.
`localaws console` prints the URL of its web console (`-open` opens it).

## 4. See and change what runs

```sh
localaws status            # every service, whether it is ready, and where
localaws services          # what the pack offers
localaws disable dynamodb  # off now, its tables discarded; nothing restarts
localaws enable dynamodb   # on again, empty
localaws logs -tail 20     # what the gateway logged (-f follows)
localaws reset             # every resource discarded, the services kept
```

To run only what a project needs, give it a `localcloud.yaml` (or run `localaws init`, which writes one and pins
the pack beside it in `localcloud.lock`):

```yaml
clouds:
  aws:
    services: [s3, sqs]
```

[The CLI reference](reference/cli.md) has every key, flag and variable.

## 5. Stop

```sh
localaws stop
```

```text
aws stopped
deleted kind cluster localcloud
```

The kind cluster goes too, because localcloud made it. `-keep-cluster` keeps it for a faster next start.
