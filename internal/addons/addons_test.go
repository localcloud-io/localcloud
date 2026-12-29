// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package addons

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/blairham/cluster-providers/addon"
	"github.com/blairham/cluster-providers/cluster"
	"github.com/blairham/cluster-providers/plugin"
	"github.com/blairham/stack-spec/engine"

	"github.com/localcloud-io/localcloud/internal/config"
)

type session struct{ kind engine.SessionKind }

func (s *session) Cluster() engine.Cluster                    { return engine.Cluster{Provider: "fake", Name: "x"} }
func (s *session) Kubeconfig(context.Context) ([]byte, error) { return nil, errors.New("fake") }
func (s *session) Capabilities() cluster.Capabilities         { return cluster.Capabilities{} }
func (s *session) Host() (cluster.Session, bool)              { return nil, false }
func (s *session) Names() cluster.NameMap                     { return nil }
func (s *session) Close() error                               { return nil }
func (s *session) Kind() engine.SessionKind                   { return s.kind }

// journal records what the fake add-ons did, in order, and which are on
// the cluster.
type journal struct {
	on     map[string]bool
	events []string
}

type typedOptions struct {
	Config string `yaml:"config"`
}

// driver is a fake add-on driver: typed options, raw (plugin) options, or
// none.
type driver struct {
	j    *journal
	name string
	opts string // "typed", "raw" or ""
}

func (d *driver) Name() string { return d.name }

func (d *driver) Options() any {
	switch d.opts {
	case "typed":
		return &typedOptions{}
	case "raw":
		return plugin.NewRawOptions(nil)
	}
	return nil
}

func (d *driver) Open(_ context.Context, options any, s cluster.Settings) (addon.Addon, error) {
	desc := ""
	switch o := options.(type) {
	case *typedOptions:
		desc = o.Config
	case *plugin.RawOptions:
		b, err := o.YAML()
		if err != nil {
			return nil, err
		}
		desc = strings.TrimSpace(string(b))
	}
	return &fakeAddon{d: d, desc: desc, owner: s.Owner}, nil
}

type fakeAddon struct {
	d           *driver
	desc, owner string
}

func (a *fakeAddon) Name() string { return a.d.name }

func (a *fakeAddon) Install(context.Context, cluster.Session) (*addon.Status, error) {
	a.d.j.events = append(a.d.j.events, "install "+a.d.name+" "+a.desc+" "+a.owner)
	a.d.j.on[a.d.name] = true
	return &addon.Status{Installed: true, Ready: true}, nil
}

func (a *fakeAddon) Status(context.Context, cluster.Session) (*addon.Status, error) {
	on := a.d.j.on[a.d.name]
	return &addon.Status{Installed: on, Ready: on}, nil
}

func (a *fakeAddon) Uninstall(context.Context, cluster.Session) error {
	a.d.j.events = append(a.d.j.events, "uninstall "+a.d.name)
	delete(a.d.j.on, a.d.name)
	return nil
}

func newRuntime(t *testing.T) (*Runtime, *journal) {
	t.Helper()
	j := &journal{on: map[string]bool{}}
	reg := addon.NewRegistry()
	for _, d := range []*driver{{j: j, name: "typed", opts: "typed"}, {j: j, name: "raw", opts: "raw"}, {j: j, name: "bare"}} {
		if err := reg.Register(d); err != nil {
			t.Fatal(err)
		}
	}
	r, err := New(Options{Registry: reg, Owner: "localcloud", Stderr: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	return r, j
}

func TestInstallAndUninstallInOrder(t *testing.T) {
	r, j := newRuntime(t)
	ctx, s := context.Background(), &session{kind: engine.SessionKubernetes}
	list := []config.Addon{
		{Name: "typed", Options: []byte(`{"config":"c.yaml"}`)},
		{Name: "raw", Options: []byte(`{"a":{"b":1}}`)},
		{Name: "bare"},
	}
	installed, err := r.Install(ctx, s, list)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(installed, []string{"typed", "raw", "bare"}) {
		t.Errorf("installed %q", installed)
	}
	if err := r.Uninstall(ctx, s, list); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"install typed c.yaml localcloud", `install raw {"a": {"b": 1}} localcloud`, "install bare  localcloud",
		"uninstall bare", "uninstall raw", "uninstall typed",
	}
	if !slices.Equal(j.events, want) {
		t.Errorf("events %q\nwant %q", j.events, want)
	}
}

// An add-on already on the cluster is installed (idempotently) but not
// reported as installed: it is someone else's, and the runtime's
// Env.Installed leaves it out.
func TestInstallReportsOnlyWhatItInstalled(t *testing.T) {
	r, j := newRuntime(t)
	ctx, s := context.Background(), &session{kind: engine.SessionKubernetes}
	j.on["bare"] = true // someone else's
	installed, err := r.Install(ctx, s, []config.Addon{{Name: "bare"}, {Name: "raw"}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(installed, []string{"raw"}) {
		t.Errorf("installed %q, want only raw", installed)
	}
	// The second time, neither is new.
	if installed, err = r.Install(ctx, s, []config.Addon{{Name: "bare"}, {Name: "raw"}}); err != nil ||
		len(installed) != 0 {
		t.Errorf("second install: %q %v", installed, err)
	}
	// stop -v passes only localcloud's: raw goes, bare stays.
	if err := r.Uninstall(ctx, s, []config.Addon{{Name: "raw"}}); err != nil {
		t.Fatal(err)
	}
	if !j.on["bare"] || j.on["raw"] {
		t.Errorf("on the cluster: %v", j.on)
	}
}

func TestInstallRefusals(t *testing.T) {
	r, j := newRuntime(t)
	ctx, kube := context.Background(), &session{kind: engine.SessionKubernetes}
	for _, c := range []struct {
		inErr string
		a     config.Addon
	}{
		{a: config.Addon{Name: "typed", Options: []byte(`{"nope":1}`)}, inErr: "nope"},
		{a: config.Addon{Name: "bare", Options: []byte(`{"x":1}`)}, inErr: "takes no options"},
		// No plugin host: an add-on not compiled in is unknown.
		{a: config.Addon{Name: "eks"}, inErr: `unknown add-on "eks"`},
	} {
		if _, err := r.Install(ctx, kube, []config.Addon{c.a}); err == nil || !strings.Contains(err.Error(), c.inErr) {
			t.Errorf("%s: %v, want %q", c.a.Name, err, c.inErr)
		}
	}
	_, err := r.Install(ctx, &session{kind: engine.SessionDocker}, []config.Addon{{Name: "bare"}})
	if err == nil || !strings.Contains(err.Error(), "needs a Kubernetes cluster") {
		t.Errorf("docker session: %v", err)
	}
	if len(j.events) != 0 {
		t.Errorf("something was installed: %q", j.events)
	}
}
