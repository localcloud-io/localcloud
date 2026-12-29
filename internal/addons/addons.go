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
	"github.com/blairham/stack-spec/engine"
	"go.yaml.in/yaml/v3"

	"github.com/localcloud-io/localcloud/internal/config"
)

// Installer installs and uninstalls add-ons on a session.
type Installer interface {
	// Install installs each add-on, in order, and waits until it is ready.
	Install(ctx context.Context, s cluster.Session, addons []config.Addon) error
	// Uninstall removes each add-on, last first, reporting every failure.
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
	rt *cpruntime.Runtime
}

var _ Installer = (*Runtime)(nil)

// New returns a Runtime.
func New(o Options) (*Runtime, error) {
	reg := o.Registry
	if reg == nil {
		reg = addon.NewRegistry()
	}
	rt, err := cpruntime.New(cpruntime.Options{
		Addons:   reg,
		Plugins:  o.Plugins,
		Stderr:   o.Stderr,
		Tool:     "localcloud",
		Owner:    o.Owner,
		StateDir: o.StateDir,
		Env:      o.Env,
	})
	if err != nil {
		return nil, err
	}
	return &Runtime{rt: rt}, nil
}

// Close implements Installer.
func (r *Runtime) Close() { _ = r.rt.Close() } //nolint:errcheck // it always succeeds

// Install implements Installer.
func (r *Runtime) Install(ctx context.Context, s cluster.Session, addons []config.Addon) error {
	if err := kubernetes(s, addons); err != nil {
		return err
	}
	for _, a := range addons {
		ad, err := r.open(ctx, a)
		if err != nil {
			return err
		}
		st, err := ad.Install(ctx, s)
		if err != nil {
			return fmt.Errorf("installing add-on %s: %w", a.Name, err)
		}
		if st != nil && st.Installed && !st.Ready {
			return fmt.Errorf("add-on %s is installed but not ready", a.Name)
		}
	}
	return nil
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
