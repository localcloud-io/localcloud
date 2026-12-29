# CLI reference

`localcloud <command> <cloud> [flags]`. Flags may come before or after the cloud. The cloud may be left out
when the configuration (and what is running) names exactly one. Run as **`localaws`** (a symlink to the same
binary), the cloud is `aws` and is never typed: `localaws start` is `localcloud start aws`.

| Command | What it does |
|---|---|
| `start [flags]` | Open the runtime's session (making the kind cluster if needed), launch the cloud's pack and install its services. Waits until they are ready. |
| `stop [-keep-cluster]` | Uninstall the cloud's services. Deletes the kind cluster too when localcloud made it and no other cloud runs there. |
| `status [-json]` | Each installed service, whether it is ready, and its endpoint. Exit 1 when nothing runs. |
| `logs [-f] [-tail N]` | What the cloud's workloads log, read through the session. |
| `reset [service...]` | Discard every resource (or only the named services'); the services keep running. |
| `env` | `export` lines for the cloud's tools: `eval "$(localaws env)"`. |
| `services` | The services the pack offers, and which run by default. |
| `enable <service>...` | Start services in place. |
| `disable <service>...` | Stop services in place, discarding their state. |
| `console [-open]` | Print (or open) the cloud's endpoint, where a browser finds the pack's console. |
| `init [-locked] [cloud...]` | Write `localcloud.yaml` naming the clouds (when the project has none), then pin their packs in `localcloud.lock`. `-locked` changes nothing and fails unless the lock already answers. |
| `update [address...]` | Move the packs' pins to the newest versions their constraints allow. |
| `plugin list \| search <text> \| path <address> \| mirror <dir> \| prune` | The plugin registry's commands: what is pinned and cached, the index, the binary a pack runs from, an offline mirror, and removing cached versions no lock pins. |
| `plugin dev link <address> <path> \| unlink \| list \| trust` | Run a local build of a pack (a binary or a Go module directory) in place of the published one. A frozen run (`CI` set) refuses an override. |
| `version` | The version (also `-v`, `--version`). |
| `help` | The usage (also `-h`, `--help`). |

Exit status: 0 on success, 1 on failure, 2 for a usage error.

## start flags

| Flag | Default | |
|---|---|---|
| `-runtime kind\|docker` | `kind` | `kind`: a one-node kind cluster localcloud makes. `docker`: this machine's docker daemon, no cluster. |
| `-cluster NAME` | `localcloud` | The kind cluster. |
| `-services a,b` | the configuration's, else the pack's defaults | The services to run. |
| `-port N` | the cloud's well-known port (aws: 4566) | The port on this machine clients use. |
| `-set key=value` | | A pack option (repeatable). The AWS pack's are in [its reference](https://github.com/localcloud-io/localcloud-aws/blob/main/docs/reference/pack.md). |

A kind cluster publishes its ports when it is made: the port of every configured cloud, mapped to that cloud's
node port (aws: 30566). An existing cluster keeps the ports it was made with.

## Configuration

Flags win, then variables, then the project file, then the user file.

**Project:** `localcloud.yaml`, found from the working directory up. The lock, `localcloud.lock`, sits beside it.

**User:** `$XDG_CONFIG_HOME/localcloud/config.yaml` (default `~/.config/localcloud/config.yaml`), with the same
keys. Without a project file, the lock is `localcloud.lock` beside it.

```yaml
runtime: kind          # or docker
cluster: localcloud    # the kind cluster
clouds:
  aws:
    services: [s3, sqs]        # none: the pack's defaults
    port: 4566                 # the port on this machine
    options:                   # the pack's own options
      image: ghcr.io/localcloud-io/localcloud-aws:0.0.0
    pack: ">= 0.0.0, < 0.1.0"  # the pack's version constraint (this is the default)
```

An unknown key is an error, so a typo is never silently ignored.

**Variables:** `LOCALCLOUD_RUNTIME`, `LOCALCLOUD_CLUSTER`, `LOCALCLOUD_SERVICES` (comma-separated) and
`LOCALCLOUD_PORT`, for the cloud the command acts on.

**State:** `$XDG_STATE_HOME/localcloud` (default `~/.local/state/localcloud`): `state.json` records where each
cloud was started, so `stop`, `status` and `logs` find it there whatever the configuration says now, and the
kind provider keeps its kubeconfigs under `kind/`. `~/.kube/config` is never written.

## localaws's old configuration

Run as `localaws`, localcloud also reads what localaws read, when its own is absent, and says so once per run:

| Old | Read as |
|---|---|
| `.localaws.yaml` (`services:`) | the project's `clouds.aws.services`, when there is no `localcloud.yaml` |
| `$XDG_CONFIG_HOME/localaws/config.yaml` | the user file, when there is no `localcloud/config.yaml`: `listen` is the port, `image` the pack's `image` option, `runtime` and `cluster` as they were (`logFormat` is ignored) |
| `LOCALAWS_RUNTIME`, `LOCALAWS_CLUSTER`, `LOCALAWS_SERVICES` | the same settings, under `LOCALCLOUD_*` |
| `LOCALAWS_LISTEN`, `LOCALAWS_IMAGE`, `LOCALAWS_ENDPOINT` | the port, and the pack's `image` and `endpoint` options |

`runtime: process` is gone: use `docker`.
