# Contributing

Thank you for considering a contribution. Please read this before opening a pull request.

## Two rules for the core

1. **No cloud in the core.** The CLI and the `pack` contract are cloud-neutral: nothing outside a pack names
   a cloud, its services, its SDKs or its credentials. A cloud's code lives in its pack's repository
   (`localcloud-aws` for AWS).
2. **The conformance suite is the contract.** A change to what a pack must do is a case in
   `pack/conformance`, with a fault pack in its tests that the case must fail. A case no fault pack fails
   proves nothing.

## The Contributor License Agreement

Contributions require a signed CLA; the text is in [`CLA.md`](CLA.md).

**Why.** The project may need to offer different licensing terms in future. That is only possible if one
party can license the whole work, and copyright in a contribution stays with its author unless licensed
onward.

The CLA does **not** take your copyright. You keep it; you grant a license broad enough to include
sublicensing, and you affirm the work is your own, including that no employer holds rights to it.

## Practical

- Open an issue before a large change, so the design can be agreed first.
- Work on a branch and open a pull request against `main`.
- Commit messages explain the **why**, not a restatement of the diff.
- **The pull request title is a [Conventional Commit](https://www.conventionalcommits.org/en/v1.0.0/)**,
  and it is the changelog entry and the version bump: the repository squash-merges with the title as the
  commit subject, and release-please reads the subjects. The required **PR title** check fails one that is
  not.

  | Title | Bump | `CHANGELOG.md` |
  |---|---|---|
  | `feat!:` / `fix!:` (any type with `!`) | minor before 1.0, then major | Breaking Changes |
  | `feat:` | minor | Added |
  | `fix:` (a compatible security fix too) | patch | Fixed |
  | `perf:` / `revert:` | patch | Performance / Reverted |
  | `docs:` `ci:` `build:` `refactor:` `test:` `chore:` `style:` | none | hidden |

  The text after the colon is the entry, so write it for someone upgrading. A `BREAKING CHANGE: …` footer in
  the PR body also marks it breaking. Before 1.0 a breaking change bumps the minor version.
- **Releases are release-please's.** Every merge updates one standing pull request with the next versions
  and their `CHANGELOG.md` sections: the CLI (`vX.Y.Z`) and the `pack` module (`pack/vX.Y.Z`) release on
  their own. Merging it is the release. Never tag by hand.
- Commits must be signed.
- Every `.go` file carries the two-line SPDX header; the pre-commit hook fails without it.
- `pre-commit install` once per checkout. The hooks format, lint, scan for secrets and check for vulnerable
  dependencies on every commit; never bypass them.
- `go test -race ./...` (in each module) must pass, and new behavior needs a test. Tests never touch your
  real home directory, kubeconfig or docker context.

Please also read the [Code of Conduct](CODE_OF_CONDUCT.md). Security issues go through
[SECURITY.md](SECURITY.md), never a public issue.
