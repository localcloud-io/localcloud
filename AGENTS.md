# AGENTS.md: localcloud

Guidance for AI coding agents working in this repository. `CLAUDE.md` imports this file.

## Project overview

**LocalCloud** runs clouds on this machine as **cloud packs**: signed registry plugins at
`cloud/<cloud>/pack`, written against this repository's `pack` contract and held to its conformance suite. The
CLI is `localcloud`; `localaws` is the same binary, aliased to the AWS pack. AWS is the first pack
(`localcloud-io/localcloud-aws`).

- Module path: `github.com/localcloud-io/localcloud`, Go 1.27 (pinned in `.tool-versions`; move it and
  `go.mod`'s `go` directive together).
- **No cloud in the core.** Nothing in this repository names a cloud's services, SDKs or credentials; that
  belongs in a pack.
- The CLI never writes `~/.kube/config` and never changes the current kube or docker context.

## Quick reference

```sh
make build        # -> dist/localcloud, plus build and vet in every module
make test         # go test -race in every module
go test ./cmd/localcloud -run TestRun -v
```

## Layout

```
cmd/localcloud/   the CLI
```

## Conventions

- Go, gofumpt, golangci-lint v2 via the pre-commit hook (never by hand); SPDX header on every `.go` file.
  American English, no em dashes in prose.
- Conventional Commit PR titles (the `PR title` check), work on a branch and open a PR, squash-merge, signed
  commits. CONTRIBUTING.md has the details a contributor needs.
- The baseline's synced files (`.golangci.yml`, `.pre-commit-config.yaml`, `.gitleaks.toml`, `.yamllint.yml`,
  `.editorconfig`, `.github/renovate.json5`, `.github/CODEOWNERS`, the Scorecard and CodeQL workflows) are
  rendered by `blairham/.github`'s `baseline sync -repo localcloud -overrides <localcloud-io/.github>/overrides`;
  never hand-edit them. localcloud-io/.github lists this repository in its `repos.yml`, so its weekly drift
  check covers it.

## CI/CD

- `ci.yml` calls `blairham/.github`'s `go-ci.yml` (Pre-commit, Build and test, Fuzz); its checks report as
  `CI / <job>`.
- `pr-title.yml` requires a Conventional Commit title: it is the changelog entry and the bump.
- Releases are release-please's (`release-please.yml`): merging its release pull request tags and calls
  `release.yml`, which runs `go-release.yml` with GoReleaser (`.goreleaser.yaml`). The first release is
  `v0.0.0`.
- The repository needs: the `RELEASE_APP_CLIENT_ID` variable and `RELEASE_APP_PRIVATE_KEY` secret of the
  org's own `localcloud-release` App (never an App of a personal account), private vulnerability reporting, and
  a `main` ruleset requiring the CI, CodeQL and PR title checks.

## Testing

- `go test -race ./...` needs no cloud account, no network and no docker. Tests never touch real user state:
  `t.TempDir()` and `t.Setenv` for `HOME`, `KUBECONFIG`, `DOCKER_CONFIG` and the XDG directories.
- New behavior comes with a test in the same pull request; a bug fix, the test that would have caught it.
