// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package addons installs the add-ons localcloud.yaml lists on the cluster
// a cloud runs on, after its pack, through cluster-providers' runtime: each
// add-on is the plugin localcloud-io/cluster/addon/<name>, which the runtime
// resolves, verifies and launches through localcloud's own plugin host.
package addons

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/blairham/cluster-providers/addon"
	"github.com/blairham/cluster-providers/cluster"
	"github.com/blairham/cluster-providers/plugin"
	cpruntime "github.com/blairham/cluster-providers/runtime"
	"github.com/blairham/stack-spec/backends"
	"github.com/blairham/stack-spec/engine"
	"go.yaml.in/yaml/v3"

	"github.com/localcloud-io/localcloud/internal/config"
)

// Installer installs and uninstalls add-ons on a session.
type Installer interface {
	// Install installs each add-on, in order, and waits until it is ready.
	// It returns the names of the add-ons it installed: those that were
	// not on the cluster before (cluster-providers' runtime's
	// Env.Installed). One that was already there is someone else's, or an
	// earlier start's, and is not among them.
	Install(ctx context.Context, s cluster.Session, addons []config.Addon) ([]string, error)
	// Uninstall removes each add-on, last first, reporting every failure.
	// The caller passes only the add-ons localcloud installed.
	Uninstall(ctx context.Context, s cluster.Session, addons []config.Addon) error
	// Close stops the plugins it launched.
	Close()
}

// Options configure a Runtime.
type Options struct {
	// Plugins finds the add-ons' plugins: localcloud's plugin host.
	Plugins cpruntime.Source
	// Registry holds compiled-in add-ons; nil means none, so every add-on
	// is a plugin. Tests register fakes in it.
	Registry *addon.Registry
	// Stderr receives the plugins' stderr.
	Stderr io.Writer
	// Owner marks what the add-ons create.
	Owner string
	// StateDir is where add-ons may keep files.
	StateDir string
	// Env is the plugins' whole environment.
	Env []string
}

// Runtime is Installer on cluster-providers' runtime.
type Runtime struct {
	rt      *cpruntime.Runtime
	session *sessionDriver
}

var _ Installer = (*Runtime)(nil)

// New returns a Runtime.
func New(o Options) (*Runtime, error) {
	reg := o.Registry
	if reg == nil {
		reg = addon.NewRegistry()
	}
	sd := &sessionDriver{}
	providers := cluster.NewRegistry()
	if err := providers.Register(sd); err != nil {
		return nil, err
	}
	rt, err := cpruntime.New(cpruntime.Options{
		Providers: providers,
		Addons:    reg,
		Plugins:   o.Plugins,
		Stderr:    o.Stderr,
		Tool:      "localcloud",
		Owner:     o.Owner,
		StateDir:  o.StateDir,
		Env:       o.Env,
	})
	if err != nil {
		return nil, err
	}
	return &Runtime{rt: rt, session: sd}, nil
}

// Close implements Installer.
func (r *Runtime) Close() { _ = r.rt.Close() } //nolint:errcheck // it always succeeds

// Install implements Installer: the runtime's Up, on a provider that is
// the session localcloud already opened, installs the add-ons and reports
// which it installed (Env.Installed). The environment is closed without
// a Down: the session stays localcloud's.
func (r *Runtime) Install(ctx context.Context, s cluster.Session, addons []config.Addon) ([]string, error) {
	if err := kubernetes(s, addons); err != nil {
		return nil, err
	}
	if len(addons) == 0 {
		return nil, nil
	}
	choices := make([]cpruntime.AddonChoice, 0, len(addons))
	for _, a := range addons {
		c := cpruntime.AddonChoice{Name: a.Name}
		if a.HasOptions() {
			c.Options = a.Options // JSON is YAML
		}
		choices = append(choices, c)
	}
	r.session.s = s
	defer func() { r.session.s = nil }()
	env, err := r.rt.Up(ctx, cpruntime.Backend{
		Resolved: &backends.Resolved{Provider: backends.Value[string]{Value: sessionProvider}},
		Name:     s.Cluster().Name,
		Addons:   choices,
	})
	if err != nil {
		return nil, err
	}
	installed := env.Installed
	for _, a := range addons {
		if st := env.Addons[a.Name]; st != nil && st.Installed && !st.Ready {
			err = errors.Join(err, fmt.Errorf("add-on %s is installed but not ready", a.Name))
		}
	}
	return installed, errors.Join(err, env.Close())
}

// Uninstall implements Installer.
func (r *Runtime) Uninstall(ctx context.Context, s cluster.Session, addons []config.Addon) error {
	if err := kubernetes(s, addons); err != nil {
		return err
	}
	var errs []error
	for i := len(addons) - 1; i >= 0; i-- {
		a := addons[i]
		ad, err := r.open(ctx, a)
		if err == nil {
			err = ad.Uninstall(ctx, s)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("uninstalling add-on %s: %w", a.Name, err))
		}
	}
	return errors.Join(errs...)
}

// kubernetes refuses add-ons on a session that is not a Kubernetes
// cluster's, as the runtime's Up does.
func kubernetes(s cluster.Session, addons []config.Addon) error {
	if k := engine.KindOf(s); len(addons) > 0 && k != engine.SessionKubernetes {
		return fmt.Errorf("add-on %q needs a Kubernetes cluster (runtime kind), not a %s session", addons[0].Name, k)
	}
	return nil
}

// open launches the add-on's plugin (or finds it compiled in) and opens it
// with its options.
func (r *Runtime) open(ctx context.Context, a config.Addon) (addon.Addon, error) {
	d, err := r.rt.Addon(ctx, a.Name)
	if err != nil {
		return nil, err
	}
	opts, err := decodeOptions(d, a)
	if err != nil {
		return nil, err
	}
	ad, err := d.Open(ctx, opts, r.rt.Settings())
	if err != nil {
		return nil, fmt.Errorf("add-on %s: %w", a.Name, err)
	}
	if ad == nil {
		return nil, fmt.Errorf("add-on %s: the driver returned no add-on", a.Name)
	}
	return ad, nil
}

// decodeOptions decodes a's options into a new value of d's options type:
// a plugin's are checked against the schema it reports, a compiled-in
// add-on's decoded strictly.
func decodeOptions(d addon.Driver, a config.Addon) (any, error) {
	v := d.Options()
	set := a.HasOptions()
	switch {
	case v == nil && !set:
		return nil, nil //nolint:nilnil // an add-on that takes no options is given none
	case v == nil:
		return nil, fmt.Errorf("add-on %s takes no options", a.Name)
	case !set:
		return v, nil
	}
	// JSON is YAML, so the options go to the add-on as they were read.
	if raw, ok := v.(*plugin.RawOptions); ok {
		if err := raw.Set(a.Options); err != nil {
			return nil, fmt.Errorf("add-on %s options: %w", a.Name, err)
		}
		return raw, nil
	}
	dec := yaml.NewDecoder(bytes.NewReader(a.Options))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("add-on %s options: %w", a.Name, err)
	}
	return v, nil
}
