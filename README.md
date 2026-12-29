# LocalCloud

[![CI](https://github.com/localcloud-io/localcloud/actions/workflows/ci.yml/badge.svg)](https://github.com/localcloud-io/localcloud/actions/workflows/ci.yml)
[![CodeQL](https://github.com/localcloud-io/localcloud/actions/workflows/codeql.yml/badge.svg)](https://github.com/localcloud-io/localcloud/actions/workflows/codeql.yml)
[![OpenSSF Scorecard](https://api.securityscorecards.dev/projects/github.com/localcloud-io/localcloud/badge)](https://scorecard.dev/viewer/?uri=github.com/localcloud-io/localcloud)
[![Go Reference](https://pkg.go.dev/badge/github.com/localcloud-io/localcloud.svg)](https://pkg.go.dev/github.com/localcloud-io/localcloud)
[![Go version](https://img.shields.io/github/go-mod/go-version/localcloud-io/localcloud)](go.mod)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

**LocalCloud** runs clouds on your machine. Each cloud is a **cloud pack**: a signed plugin that runs that
cloud's emulated services in a kind cluster or in docker and tells your tools where they are. AWS is the first
pack ([localcloud-aws](https://github.com/localcloud-io/localcloud-aws)).

> [!WARNING]
> LocalCloud is a **test tool**. Emulated services accept any credentials and hold data in memory. Run it on
> networks you control, never expose it to the internet, and never put real credentials or data in it. See
> [SECURITY.md](SECURITY.md).

## Why

Code written for a cloud should run on a laptop and in CI without a cloud account, and the same way on every
machine. LocalCloud keeps the machinery (clusters, docker, downloads, signatures, pinning) in one CLI and puts
each cloud's behavior in a pack that releases on its own and is held to one contract.

## What works

Pre-release.

- **The CLI**: `start`, `stop`, `status`, `logs`, `reset`, `env`, `services`, `enable`, `disable`, `console`,
  `init`, `update`, `plugin`, on a kind cluster it makes (the default) or on docker; `localaws` is the same
  binary with the AWS pack chosen, and reads localaws's old configuration.
- **The pack contract** ([`pack/`](pack/README.md)): the `Pack` interface, one plugin family per cloud, the gRPC
  wire protocol, and a conformance suite that runs in process and dialed and is proven against nine broken packs.
- **AWS**, the first pack ([localcloud-aws](https://github.com/localcloud-io/localcloud-aws)), passes it.

## Quick start

```sh
brew install localcloud-io/tap/localcloud
localaws start
eval "$(localaws env)"
aws s3 mb s3://my-bucket
localaws stop
```

[docs/getting-started.md](docs/getting-started.md) walks through it.

## How it runs

The CLI brings up a kind cluster or a docker session through cluster-providers, downloads the cloud's pack (a
plugin verified by signature, pinned in `localcloud.lock`, and listed in the index this repository's
`index.yml` signs), and hands the pack that session to install its services on. See
[docs/architecture/overview.md](docs/architecture/overview.md).

## Documentation

Start with [docs/README.md](docs/README.md).

### Known gaps

- Runtimes are kind and docker; an existing cluster is not offered yet.
- A kind cluster's ports are fixed when it is made: a cloud configured later is reachable on it only after
  `stop` deletes it and `start` makes it again.
- The contract is v0 until a second cloud's pack passes conformance.

## Tests

```sh
make test   # go test -race in every module; no cloud account, no network
test/e2e/aws.sh <localcloud> <aws pack> <gateway image> [port]   # the real thing on docker (CI's E2E job)
```

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md); contributions need the [CLA](CLA.md).

## Security

See [SECURITY.md](SECURITY.md). Report vulnerabilities privately through **Security → Report a
vulnerability**.

## License

Apache-2.0; see [LICENSE](LICENSE) and [NOTICE](NOTICE).
