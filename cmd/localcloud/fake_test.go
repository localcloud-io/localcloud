// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/blairham/cluster-providers/cluster"
	"github.com/blairham/stack-spec/engine"

	"github.com/localcloud-io/localcloud/internal/addons"
	"github.com/localcloud-io/localcloud/internal/config"
	"github.com/localcloud-io/localcloud/internal/packs"
	"github.com/localcloud-io/localcloud/internal/runtime"
	"github.com/localcloud-io/localcloud/pack"
)

// fakeSession is a session that is only an identity.
type fakeSession struct{ id string }

func (s *fakeSession) Cluster() engine.Cluster {
	return engine.Cluster{Provider: "fake", Name: s.id, ID: s.id}
}
func (s *fakeSession) Kubeconfig(context.Context) ([]byte, error) { return nil, errors.New("fake") }
func (s *fakeSession) Capabilities() cluster.Capabilities         { return cluster.Capabilities{} }
func (s *fakeSession) Host() (cluster.Session, bool)              { return nil, false }
func (s *fakeSession) Names() cluster.NameMap                     { return nil }
func (s *fakeSession) Close() error                               { return nil }

// fakeSessions records what was opened and deleted; a kind cluster exists
// once opened with create.
type fakeSessions struct {
	clusters map[string]bool
	opened   []runtime.Target
	deleted  []string
	mu       sync.Mutex
}

func newFakeSessions() *fakeSessions { return &fakeSessions{clusters: map[string]bool{}} }

func (f *fakeSessions) Open(_ context.Context, t runtime.Target, create bool) (cluster.Session, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, t)
	id := t.Runtime
	created := false
	if t.Runtime == config.RuntimeKind {
		id = "kind-" + t.Cluster
		if !f.clusters[t.Cluster] {
			if !create {
				return nil, false, fmt.Errorf("%s: %w", t, runtime.ErrNotRunning)
			}
			f.clusters[t.Cluster], created = true, true
		}
	}
	return &fakeSession{id: id}, created, nil
}

func (f *fakeSessions) Delete(_ context.Context, t runtime.Target) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t.Runtime == config.RuntimeKind {
		delete(f.clusters, t.Cluster)
		f.deleted = append(f.deleted, t.Cluster)
	}
	return nil
}

// fakePack keeps installed services per session, as a pack would on the
// session's cluster.
type fakePack struct {
	installed map[string][]string
	requests  []pack.Request
	resets    [][]string
	mu        sync.Mutex
}

var fakeServices = []string{"alpha", "beta", "gamma"}

func newFakePack() *fakePack { return &fakePack{installed: map[string][]string{}} }

func (p *fakePack) Info(context.Context) (pack.Info, error) {
	return pack.Info{Cloud: "fake", Name: "Fake", Version: "1.0.0", Services: []pack.Service{
		{Name: "alpha", Default: true, Description: "the first"},
		{Name: "beta", Default: true},
		{Name: "gamma"},
	}}, nil
}

func (p *fakePack) status(id string) pack.Status {
	var st pack.Status
	for _, n := range p.installed[id] {
		st.Services = append(st.Services, pack.ServiceStatus{Name: n, Ready: true, Endpoint: "http://localhost:9999"})
	}
	return st
}

func (p *fakePack) Install(_ context.Context, s cluster.Session, r pack.Request) (pack.Status, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, r)
	want := r.Services
	if len(want) == 0 {
		want = []string{"alpha", "beta"}
	}
	// Info's own services first, in its order; any other name but
	// "unknown" is taken too, so the alias's tests can name AWS's.
	var names []string
	for _, n := range fakeServices {
		if slices.Contains(want, n) {
			names = append(names, n)
		}
	}
	for _, n := range want {
		if n == "unknown" {
			return pack.Status{}, fmt.Errorf("no service %q", n)
		}
		if !slices.Contains(fakeServices, n) {
			names = append(names, n)
		}
	}
	p.installed[s.Cluster().ID] = names
	return p.status(s.Cluster().ID), nil
}

func (p *fakePack) Status(_ context.Context, s cluster.Session) (pack.Status, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status(s.Cluster().ID), nil
}

func (p *fakePack) Reset(_ context.Context, _ cluster.Session, services []string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.resets = append(p.resets, services)
	return nil
}

func (p *fakePack) Uninstall(_ context.Context, s cluster.Session) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.installed, s.Cluster().ID)
	return nil
}

func (p *fakePack) Access(_ context.Context, s cluster.Session) (pack.Access, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.installed[s.Cluster().ID]) == 0 {
		return pack.Access{}, errors.New("nothing installed")
	}
	return pack.Access{Env: map[string]string{"FAKE_ENDPOINT": "http://localhost:9999", "FAKE_KEY": "it's"}}, nil
}

// fakeLauncher hands out one pack and records the requirements it was
// built with.
type fakeLauncher struct {
	p        pack.Pack
	requires []map[string]string
}

func (l *fakeLauncher) launcher(_ *config.Loaded, req map[string]string) (packs.Launcher, error) {
	l.requires = append(l.requires, req)
	return l, nil
}

func (l *fakeLauncher) Launch(context.Context, string) (pack.Pack, error) { return l.p, nil }
func (l *fakeLauncher) Close()                                            {}

// fakeAddons records the add-ons installed and uninstalled, and the
// requirements each installer was built with. onCluster is what the
// cluster holds: Install reports as installed only what was not there,
// as the runtime's Env.Installed does.
type fakeAddons struct {
	onCluster   map[string]bool
	installed   [][]string
	uninstalled [][]string
	plugins     []map[string]string
	requires    []map[string]string
	mu          sync.Mutex
}

func (f *fakeAddons) installer(_ *config.Loaded, requires, plugins map[string]string) (addons.Installer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requires = append(f.requires, requires)
	f.plugins = append(f.plugins, plugins)
	return f, nil
}

func names(list []config.Addon) []string {
	out := make([]string, 0, len(list))
	for _, a := range list {
		// Compact: options read back from state.json come indented.
		var b bytes.Buffer
		_ = json.Compact(&b, a.Options) //nolint:errcheck // empty options compact to nothing
		out = append(out, a.Name+b.String())
	}
	return out
}

func (f *fakeAddons) Install(_ context.Context, _ cluster.Session, list []config.Addon) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.onCluster == nil {
		f.onCluster = map[string]bool{}
	}
	f.installed = append(f.installed, names(list))
	var added []string
	for _, a := range list {
		if !f.onCluster[a.Name] {
			f.onCluster[a.Name] = true
			added = append(added, a.Name)
		}
	}
	return added, nil
}

func (f *fakeAddons) Uninstall(_ context.Context, _ cluster.Session, list []config.Addon) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.uninstalled = append(f.uninstalled, names(list))
	for _, a := range list {
		delete(f.onCluster, a.Name)
	}
	return nil
}

func (f *fakeAddons) Close() {}
