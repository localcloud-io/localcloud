# RFC 0001: clouds are packs against one contract

Status: accepted (2026-12-28).

## Decision

- The CLI is `localcloud`, an umbrella that serves each cloud as a **cloud pack**: a registry plugin at
  `cloud/<cloud>/pack`, published under the `localcloud-io` namespace and signed by a `localcloud-io`
  repository's release workflow.
- Packs implement the `pack` contract in this repository and pass its conformance suite. The contract stays
  `v0` until a second pack passes it.
- AWS is the first pack, in `localcloud-io/localcloud-aws`. `localaws` stays a command alias and a Homebrew
  alias of `localcloud`.
- One plugin family per cloud, derived by the contract (`cloud-pack/<cloud>`, type `cloud/<cloud>`), so a new
  cloud's pack needs no plugin-registry change and no localcloud release.
- localcloud publishes and signs its own plugin index (`catalog.yaml` and an index workflow here), and the
  host trusts that workflow.

## Why

Each cloud's emulation is large and moves at its own pace; the machinery around it (clusters, docker,
downloads, signatures, pinning, the dev loop) is the same for all of them. A contract with a conformance suite
keeps packs honest without the CLI knowing any cloud, and a plugin keeps cloud SDKs out of the CLI.
