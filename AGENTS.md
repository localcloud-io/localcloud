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
  belongs in a pack. The one exception is `cmd/localcloud/alias.go`: command aliases, well-known ports and an
  alias's old configuration.
- Packs come only from the registry host (`internal/packs`): signed by a `localcloud-io` repository's
  `publish-plugin.yml` at a tag, indexed by this repository's `index.yml` on main. A local build runs only as a
  dev override (`localcloud plugin dev link`), never through a back door.
- The CLI never writes `~/.kube/config` and never changes the current kube or docker context.

## Quick reference

```sh
make build        # -> dist/localcloud, plus build and vet in every module
make test         # go test -race in every module
go test ./cmd/localcloud -run TestRun -v
```

## Layout

```
cmd/localcloud/      the CLI: main.go (dispatch, usage), commands.go, cloud.go (picking the cloud, settings,
                     ports), hostcmds.go (init, update, plugin: plugin-registry's hostcmd), alias.go (the only
                     file that names a cloud: the localaws alias, aws's ports, localaws's old configuration)
internal/config/     localcloud.yaml, the user file, LOCALCLOUD_*
internal/runtime/    kind and docker sessions through cluster-providers; state.json
internal/packs/      the plugin-registry host: families, requirements, signer and index trust; launching packs
internal/addons/     localcloud.yaml's add-ons, installed after the pack through cluster-providers' runtime
internal/logs/       workloads' logs, found by localcloud's owner label
catalog.yaml         the hand-kept part of the plugin index; .github/workflows/index.yml builds and signs it
test/e2e/aws.sh      the CLI against a real AWS pack and gateway on docker (CI's E2E job)
pack/                its own module (github.com/localcloud-io/localcloud/pack, tags pack/vX.Y.Z):
  pack.go            the Pack interface, Info/Request/Status/Access, Family(cloud), Address
  plugin.go serve.go the go-plugin adapter, Serve (a pack's main) and Dial (the host's side)
  proto/ packv0/     the gRPC definition and its generated code (pack/README.md says how to regenerate)
  conformance/       the suite every pack runs against itself, in process and dialed
  internal/example/  the suite's own example pack and its fault variants
go.work              joins the two modules; Makefile targets loop over them
```

- **The suite proves itself.** Every check has a fault variant of the example pack that must fail it
  (`TestEveryFaultFailsItsCheck`), in both modes. A new check comes with a new fault.
- The session crosses the wire through cluster-providers' `plugin/session` (lent on the plugin connection's
  broker for one call), so a pack never gets a kubeconfig file or a docker context of its own.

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
  `CI / <job>`. Its own `E2E` job builds the AWS pack and gateway image from localcloud-aws's main and runs
  `test/e2e/aws.sh` on the runner's docker.
- `index.yml` rebuilds and signs `ghcr.io/localcloud-io/registry-index` from `catalog.yaml` on a catalog change,
  a pack's `plugin-released` dispatch, and every six hours. `go tool plugin-registry` (go.mod's tool directive)
  is the version it runs.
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
