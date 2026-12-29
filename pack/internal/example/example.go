// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package example is a pack for the contract's own tests: three in-memory
// services that need nothing from the session but its identity, and a set
// of faults, each of which conformance must catch.
package example

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/blairham/cluster-providers/cluster"

	"github.com/localcloud-io/localcloud/pack"
)

// Cloud is the example pack's cloud.
const Cloud = "example"

// Faults are the ways New can break the pack, by name.
var Faults = []string{
	"wrong-cloud",       // Info names another cloud
	"no-defaults",       // no service is a default
	"accepts-unknown",   // Install takes a service it does not offer
	"not-ready",         // Install returns services that are not ready
	"never-converges",   // Install keeps services the request no longer names
	"resets-unknown",    // Reset takes a service that is not installed
	"uninstall-leaves",  // Uninstall leaves the services installed
	"empty-access",      // Access returns no environment
	"access-when-empty", // Access succeeds with nothing installed
}

// Pack is the example pack.
type Pack struct {
	installed map[string][]string // session ID -> installed services, Info's order
	fault     string
	mu        sync.Mutex
}

// New returns the example pack with fault, one of Faults, or none for "".
func New(fault string) (*Pack, error) {
	if fault != "" && !slices.Contains(Faults, fault) {
		return nil, fmt.Errorf("example: no fault %q", fault)
	}
	return &Pack{installed: map[string][]string{}, fault: fault}, nil
}

var _ pack.Pack = (*Pack)(nil)

// Info implements pack.Pack.
func (p *Pack) Info(context.Context) (pack.Info, error) {
	info := pack.Info{
		Cloud:   Cloud,
		Name:    "Example",
		Version: "0.0.0",
		Services: []pack.Service{
			{Name: "store", Description: "a key-value store", Default: true},
			{Name: "queue", Description: "a queue", Default: true},
			{Name: "mail", Description: "a mail catcher"},
		},
	}
	switch p.fault {
	case "wrong-cloud":
		info.Cloud = "other"
	case "no-defaults":
		for i := range info.Services {
			info.Services[i].Default = false
		}
	}
	return info, nil
}

func key(s cluster.Session) string { return s.Cluster().Provider + "/" + s.Cluster().Name }

func (p *Pack) status(s cluster.Session) pack.Status {
	var st pack.Status
	for _, name := range p.installed[key(s)] {
		st.Services = append(st.Services, pack.ServiceStatus{
			Name:     name,
			Ready:    p.fault != "not-ready",
			Endpoint: "memory://" + key(s) + "/" + name,
		})
	}
	return st
}

// Install implements pack.Pack.
func (p *Pack) Install(ctx context.Context, s cluster.Session, r pack.Request) (pack.Status, error) {
	info, err := p.Info(ctx)
	if err != nil {
		return pack.Status{}, err
	}
	want := r.Services
	if len(want) == 0 {
		want = info.Defaults()
	}
	for _, name := range want {
		if !info.Offers(name) && p.fault != "accepts-unknown" {
			return pack.Status{}, fmt.Errorf("example: no service %q", name)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	have := p.installed[key(s)]
	var next []string
	for _, svc := range info.Services {
		if slices.Contains(want, svc.Name) || (p.fault == "never-converges" && slices.Contains(have, svc.Name)) {
			next = append(next, svc.Name)
		}
	}
	p.installed[key(s)] = next
	return p.status(s), nil
}

// Status implements pack.Pack.
func (p *Pack) Status(_ context.Context, s cluster.Session) (pack.Status, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status(s), nil
}

// Reset implements pack.Pack.
func (p *Pack) Reset(_ context.Context, s cluster.Session, services []string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, name := range services {
		if !slices.Contains(p.installed[key(s)], name) && p.fault != "resets-unknown" {
			return fmt.Errorf("example: %s is not installed", name)
		}
	}
	return nil
}

// Uninstall implements pack.Pack.
func (p *Pack) Uninstall(_ context.Context, s cluster.Session) error {
	if p.fault == "uninstall-leaves" {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.installed, key(s))
	return nil
}

// Access implements pack.Pack.
func (p *Pack) Access(_ context.Context, s cluster.Session) (pack.Access, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.installed[key(s)]) == 0 && p.fault != "access-when-empty" {
		return pack.Access{}, errors.New("example: nothing is installed")
	}
	if p.fault == "empty-access" {
		return pack.Access{}, nil
	}
	return pack.Access{Env: map[string]string{"EXAMPLE_ENDPOINT": "memory://" + key(s)}}, nil
}
