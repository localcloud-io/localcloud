# Architecture overview

```
localcloud (CLI) ──► cluster-providers runtime ──► kind | docker | existing   (compiled in)
       │                                     └──► session (kubernetes or docker)
       └──► plugin-registry host ──► cloud/<cloud>/pack (signed plugin, pinned in localcloud.lock)
                                         │
                                         └── Install(session) ─► the cloud's services, its endpoints
```

- **The CLI** owns machinery: config, the lock file, the cluster or docker session (through the shared
  runtime, never its own cluster code), downloading and verifying packs, and talking to the user.
- **A pack** owns a cloud: which services exist, how they run on a session, how they are reset, and what
  endpoints and credentials a client needs. It is a plugin binary speaking the `pack` protocol, so packs release
  on their own and the CLI carries no cloud SDK.
- **The contract** ([`pack/`](../../pack/README.md)) is a Go interface, its gRPC wire form, and a conformance
  suite every pack runs against itself. A call that needs the session lends it to the pack on the plugin
  connection's broker for that call alone.

State lives under the XDG directories. `~/.kube/config` and the current docker context are never touched.
