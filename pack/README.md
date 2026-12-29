# pack: the cloud pack contract

[![Go Reference](https://pkg.go.dev/badge/github.com/localcloud-io/localcloud/pack.svg)](https://pkg.go.dev/github.com/localcloud-io/localcloud/pack)

`github.com/localcloud-io/localcloud/pack` is what a cloud pack implements and what localcloud speaks to it:

| | |
|---|---|
| `pack.Pack` | the interface: `Info`, `Install`, `Status`, `Reset`, `Uninstall`, `Access` |
| `pack.Family(cloud)` | the plugin family, one per cloud: `cloud-pack-<cloud>`, type `cloud/<cloud>`, protocol 1 |
| `pack.Address(ns, cloud)` | the registry address, `<ns>/cloud/<cloud>/pack` |
| `pack.Serve` / `pack.Dial` | the plugin's `main` and the host's side of the wire (`packv0`, gRPC) |
| `conformance` | the suite every pack runs against itself, in process and dialed |

The contract is **v0** until a second cloud's pack passes conformance; until then any release may change it.

## A pack's conformance test

```go
func TestMain(m *testing.M) {
	if pack.Launched("aws") { // the test binary is its own plugin for the dialed run
		pack.Serve("aws", mypack.New())
		return
	}
	os.Exit(m.Run())
}

func TestConformance(t *testing.T) {
	s := scratchSession(t) // the pack's own session: docker, kind or existing
	t.Run("in-process", func(t *testing.T) {
		conformance.Run(t, conformance.Config{Cloud: "aws", Pack: mypack.New(), Session: s})
	})
	t.Run("dialed", func(t *testing.T) {
		p := conformance.Launch(t, "aws", os.Args[0])
		conformance.Run(t, conformance.Config{Cloud: "aws", Pack: p, Session: s})
	})
}
```

The checks, in order: `info`, `status-before-install`, `access-before-install`, `install-refuses-unknown`,
`install-defaults`, `install-again`, `access`, `reset`, `reset-refuses-unknown`, `install-converges`,
`uninstall`. The suite's own tests run it against an example pack and against nine broken variants of it, each of which
must fail the check about its fault.

## Regenerating the wire code

With protoc, protoc-gen-go v1.36.11 and protoc-gen-go-grpc v1.6.1, from `pack/`:

```sh
protoc -I proto --go_out=. --go_opt=module=github.com/localcloud-io/localcloud/pack \
  --go-grpc_out=. --go-grpc_opt=module=github.com/localcloud-io/localcloud/pack \
  proto/localcloud/pack/v0/pack.proto
```
