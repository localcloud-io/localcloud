# CLI reference

`localcloud <command> <cloud> [flags]`. Flags may come before or after the cloud. The cloud may be left out
when the configuration (and what is running) names exactly one. Run as **`localaws`** (a symlink to the same
binary), the cloud is `aws` and is never typed: `localaws start` is `localcloud start aws`.

| Command | What it does |
|---|---|
| `start [flags]` | Open the runtime's session (making the kind cluster if needed), launch the cloud's pack and install its services. Waits until they are ready. |
| `stop [-keep-cluster] [-v]` | Uninstall the cloud's services. Deletes the kind cluster too when localcloud made it and no other cloud runs there. `-v` first uninstalls the [add-ons](#add-ons) localcloud installed (last first), and their state with them, unless another cloud runs on the cluster; an add-on that was on the cluster before is left. |
| `status [-json]` | Each installed service, whether it is ready, and its endpoint; on kind, the [engines' port pool](#the-engines-port-pool) the cluster maps; the add-ons localcloud installed. Exit 1 when nothing runs. |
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
| `-engines` | off | Run the pack's real engines: the pack option `engines=true` (see [Engines](#engines)). |
| `-engines-host-ports A-B` | the cloud's (aws: `4510-4559`) | The engines' host port pool on kind, or `none`. |
| `-engines-node-ports C-D` | the cloud's (aws: `30510-30559`) | The node ports the host pool maps to, one for one, or `none`. |

A kind cluster publishes its ports when it is made: the port of every configured cloud, mapped to that cloud's
node port (aws: 30566), and every configured cloud's engines' port pool. **An existing cluster keeps the ports
it was made with**: kind cannot add a port to a cluster. `start` says so when engines are on and the cluster
does not map the pool asked for, and `status` prints the pool the cluster maps (`unknown` for a cluster
localcloud did not make). Delete the cluster and start again to map another.

## Engines

`-engines` (or `engines: true` under the cloud, or `LOCALCLOUD_ENGINES=true`) passes the pack its `engines`
option. The AWS pack then runs real RDS, ElastiCache and MSK engines: on docker as containers on the session's
daemon, on kind in the cluster ([the pack's reference](https://github.com/localcloud-io/localcloud-aws/blob/main/docs/reference/pack.md#engines)).

> **Warning:** on the docker runtime, engines mount the Docker daemon's socket into the gateway's container
> and run the gateway as root there. That is root-equivalent access to the Docker host. Engines are **off by
> default**; turn them on only where that is acceptable.

### The engines' port pool

On kind, an engine is reached from this machine through a pool of host ports mapped one for one to node ports:
host port `4510 + i` is node port `30510 + i` (aws's default pool, the gateway's own default). localcloud maps
the pool when it makes the cluster, whether engines are on or not, so turning them on later needs no new
cluster. The two ranges hold the same number of ports (at most 1000), the node ports lie in `30000-32767`, and
no host or node port may be mapped twice (a cloud's port inside its pool is refused). `none` for both maps no
pool.

The pack is told the pool only when it is not the cloud's default. The AWS pack does not take a pool yet
(`engines-host-ports` and `engines-node-ports` options), so for now a pool other than `4510-4559` to
`30510-30559` with engines on is refused by the pack; the default needs nothing.

`status` does not list each engine's host address yet
([#7](https://github.com/localcloud-io/localcloud/issues/7)); the gateway reports it in the engine's status
message (`... from the host at 127.0.0.1:4510`), which the AWS APIs return.

## Add-ons

`addons:` lists add-ons installed on the kind cluster after the pack, in order, through cluster-providers'
runtime. Each is the plugin `localcloud-io/cluster/addon/<name>`, which `plugins:` pins with a version
constraint; localcloud's plugin host resolves it, verifies its signature (a `localcloud-io` repository's
`publish-plugin.yml` at a tag) and pins it in `localcloud.lock`, as it does a pack. The list has the shape of
stack-spec's backends files: `name`, `options` (the add-on's own, checked against the schema the plugin
reports) and `enabled` (`false` in the project file removes the user file's entry). Add-ons need the kind
runtime. `stop` leaves them installed; `stop -v` uninstalls them.

`stop -v` removes only the add-ons localcloud installed. The runtime's `Up` reports which add-ons it installed
(`Env.Installed`: those whose status said they were not on the cluster yet), and localcloud records those in
`state.json`, also across a `stop` that keeps the cluster. An add-on someone else installed first is still
installed by `start` (an install is idempotent) but is never localcloud's, so `stop -v` leaves it.

```yaml
addons:
  - name: eks
    options:
      config: kind-aws.yml
plugins:
  localcloud-io/cluster/addon/eks: ">= 0.1, < 0.2"
```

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
    engines: true              # the pack's real engines (off by default; see Engines)
    enginesHostPorts: 4510-4559    # the engines' port pool on kind (these are aws's defaults)
    enginesNodePorts: 30510-30559
addons:                        # installed after the pack (see Add-ons)
  - name: eks
    options: {config: kind-aws.yml}
plugins:                       # the add-ons' plugins and their version constraints
  localcloud-io/cluster/addon/eks: ">= 0.1, < 0.2"
```

An unknown key is an error, so a typo is never silently ignored.

**Variables:** `LOCALCLOUD_RUNTIME`, `LOCALCLOUD_CLUSTER`, `LOCALCLOUD_SERVICES` (comma-separated),
`LOCALCLOUD_PORT`, `LOCALCLOUD_ENGINES` (`true` or `false`), `LOCALCLOUD_ENGINES_HOST_PORTS` and
`LOCALCLOUD_ENGINES_NODE_PORTS`, for the cloud the command acts on.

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
