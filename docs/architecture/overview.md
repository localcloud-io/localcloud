# Architecture overview

```
localcloud (CLI) ──► cluster-providers ──► kind | docker   (compiled in: internal/runtime)
       │                              └──► session (kubernetes or docker)
       └──► plugin-registry host ──► cloud/<cloud>/pack (signed plugin, pinned in localcloud.lock: internal/packs)
                                         │
                                         └── Install(session) ─► the cloud's services, its endpoints
```

| Package | What it holds |
|---|---|
| `cmd/localcloud` | the commands; `alias.go` is the one place a cloud is named (the `localaws` alias, aws's well-known ports, localaws's old configuration) |
| `internal/config` | `localcloud.yaml`, the user file, `LOCALCLOUD_*`, merged into one cloud's settings |
| `internal/runtime` | the kind and docker sessions, and `state.json` (where each cloud was started) |
| `internal/packs` | the registry host: families, pack requirements, signer trust (`localcloud-io`'s `publish-plugin.yml` on a tag) and index trust (this repository's `index.yml` on main) |
| `internal/logs` | logs of the workloads carrying localcloud's owner label, on Kubernetes or Docker |

**Conventions a pack follows** besides the contract: it labels what it runs with localcloud's owner label
(`app.kubernetes.io/managed-by=localcloud` on Kubernetes, `io.localcloud.managed-by=localcloud` on Docker), which
is how `logs` finds it; and it takes the options `port` (the port on this machine clients use) and, on
Kubernetes, `node-port` (the node port the kind cluster maps that port to), which localcloud sets.

- **The CLI** owns machinery: config, the lock file, the cluster or docker session (through the shared
  runtime, never its own cluster code), downloading and verifying packs, and talking to the user.
- **A pack** owns a cloud: which services exist, how they run on a session, how they are reset, and what
  endpoints and credentials a client needs. It is a plugin binary speaking the `pack` protocol, so packs release
  on their own and the CLI carries no cloud SDK.
- **The contract** ([`pack/`](../../pack/README.md)) is a Go interface, its gRPC wire form, and a conformance
  suite every pack runs against itself. A call that needs the session lends it to the pack on the plugin
  connection's broker for that call alone.

State lives under the XDG directories. `~/.kube/config` and the current docker context are never touched.
