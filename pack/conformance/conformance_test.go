// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package conformance_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/blairham/cluster-providers/cluster"
	"github.com/blairham/stack-spec/engine"

	"github.com/localcloud-io/localcloud/pack"
	"github.com/localcloud-io/localcloud/pack/conformance"
	"github.com/localcloud-io/localcloud/pack/internal/example"
)

// faultEnv names the fault the test binary's example pack serves with,
// when a test launches the binary as its own plugin.
const faultEnv = "CONFORMANCE_TEST_FAULT"

func TestMain(m *testing.M) {
	if pack.Launched(example.Cloud) {
		p, err := example.New(os.Getenv(faultEnv))
		if err != nil {
			os.Exit(3)
		}
		pack.Serve(example.Cloud, p)
		return
	}
	os.Exit(m.Run())
}

// fakeSession is a session with an identity and nothing behind it, which
// is all the example pack needs.
type fakeSession struct{ name string }

func (s fakeSession) Cluster() engine.Cluster {
	return engine.Cluster{Provider: "memory", Name: s.name, ID: "id-" + s.name}
}
func (fakeSession) Kubeconfig(context.Context) ([]byte, error) { return []byte("unused"), nil }
func (fakeSession) Capabilities() cluster.Capabilities         { return cluster.Capabilities{} }
func (fakeSession) Host() (cluster.Session, bool)              { return nil, false }
func (fakeSession) Names() cluster.NameMap                     { return nil }
func (fakeSession) Close() error                               { return nil }

func inProcess(t *testing.T, fault string) pack.Pack {
	t.Helper()
	p, err := example.New(fault)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func dialed(t *testing.T, fault string) pack.Pack {
	t.Helper()
	return conformance.Launch(t, example.Cloud, os.Args[0], faultEnv+"="+fault)
}

var modes = []struct {
	name string
	pack func(*testing.T, string) pack.Pack
}{
	{"in-process", inProcess},
	{"dialed", dialed},
}

func TestTheExamplePackConforms(t *testing.T) {
	for _, m := range modes {
		t.Run(m.name, func(t *testing.T) {
			conformance.Run(t, conformance.Config{
				Cloud: example.Cloud, Pack: m.pack(t, ""), Session: fakeSession{name: "clean"},
			})
		})
	}
}

// Each fault must fail the check that is about it, in both modes: a suite
// that passes a broken pack proves nothing about a working one.
func TestEveryFaultFailsItsCheck(t *testing.T) {
	want := map[string]string{
		"wrong-cloud":       "info",
		"no-defaults":       "info",
		"accepts-unknown":   "install-refuses-unknown",
		"not-ready":         "install-defaults",
		"never-converges":   "install-converges",
		"resets-unknown":    "reset-refuses-unknown",
		"uninstall-leaves":  "uninstall",
		"empty-access":      "access",
		"access-when-empty": "access-before-install",
	}
	if len(want) != len(example.Faults) {
		t.Fatalf("the table covers %d faults, the example pack has %d", len(want), len(example.Faults))
	}
	for _, m := range modes {
		for _, fault := range example.Faults {
			t.Run(m.name+"/"+fault, func(t *testing.T) {
				failed := conformance.Check(t.Context(), conformance.Config{
					Cloud: example.Cloud, Pack: m.pack(t, fault), Session: fakeSession{name: fault},
				})
				var names []string
				for _, f := range failed {
					names = append(names, f.Check)
				}
				if !slices.Contains(names, want[fault]) {
					t.Errorf("fault %s: failed checks %v, want %s among them", fault, names, want[fault])
				}
			})
		}
	}
}

func TestACleanPackHasNoFailures(t *testing.T) {
	failed := conformance.Check(t.Context(), conformance.Config{
		Cloud: example.Cloud, Pack: inProcess(t, ""), Session: fakeSession{name: "check"},
	})
	if len(failed) != 0 {
		t.Errorf("failures: %v", failed)
	}
}

// recorder is a pack that remembers the options of every Install.
type recorder struct {
	pack.Pack
	options []map[string]string
}

func (r *recorder) Install(ctx context.Context, s cluster.Session, req pack.Request) (pack.Status, error) {
	r.options = append(r.options, req.Options)
	return r.Pack.Install(ctx, s, req)
}

func TestEveryInstallCarriesTheRunsOptions(t *testing.T) {
	rec := &recorder{Pack: inProcess(t, "")}
	opts := map[string]string{"image": "built-here:dev"}
	if failed := conformance.Check(t.Context(), conformance.Config{
		Cloud: example.Cloud, Pack: rec, Session: fakeSession{name: "options"}, Options: opts,
	}); len(failed) != 0 {
		t.Fatalf("failures: %v", failed)
	}
	if len(rec.options) < 4 {
		t.Fatalf("%d installs recorded, want at least 4", len(rec.options))
	}
	for i, o := range rec.options {
		if o["image"] != "built-here:dev" {
			t.Errorf("install %d had options %v", i, o)
		}
	}
}

func TestCheckRefusesAnUnusableConfig(t *testing.T) {
	for name, cfg := range map[string]conformance.Config{
		"no pack":    {Cloud: example.Cloud, Session: fakeSession{}},
		"no session": {Cloud: example.Cloud, Pack: inProcess(t, "")},
		"bad cloud":  {Cloud: "Not A Cloud", Pack: inProcess(t, ""), Session: fakeSession{}},
	} {
		failed := conformance.Check(t.Context(), cfg)
		if len(failed) != 1 || failed[0].Check != "config" {
			t.Errorf("%s: %v, want one config failure", name, failed)
		}
	}
}

func TestChecksAreListedInOrder(t *testing.T) {
	got := strings.Join(conformance.Checks(), " ")
	if !strings.HasPrefix(got, "info ") || !strings.HasSuffix(got, " uninstall") {
		t.Errorf("Checks() = %s: info runs first and uninstall last", got)
	}
}
