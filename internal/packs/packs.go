// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package packs finds, verifies and launches cloud packs through the
// plugin registry host (github.com/blairham/plugin-registry): each cloud's
// pack is the plugin localcloud-io/cloud/<cloud>/pack, pinned in
// localcloud.lock, signed by a localcloud-io repository's release workflow,
// and listed in the index localcloud's own index workflow builds.
package packs

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/blairham/cluster-providers/plugin"
	"github.com/blairham/plugin-registry/family"
	"github.com/blairham/plugin-registry/host"
	"github.com/blairham/plugin-registry/launch"

	"github.com/localcloud-io/localcloud/internal/config"
	"github.com/localcloud-io/localcloud/pack"
)

const (
	// Namespace is the registry namespace packs are published in.
	Namespace = "localcloud-io"
	// HostName is the host's name, for the registry and its dev files.
	HostName = "localcloud"
	// IndexWorkflow is the one workflow trusted to sign the plugin index:
	// localcloud's own index.yml, on main.
	IndexWorkflow = `^https://github\.com/localcloud-io/localcloud/\.github/workflows/index\.yml@refs/heads/main$`
)

// Address is cloud's pack's address.
func Address(cloud string) string { return pack.Address(Namespace, cloud) }

// Config is the host for one run.
type Config struct {
	// Stderr receives the host's notices and the packs' stderr.
	Stderr io.Writer
	// Requires maps each cloud to its pack's version constraint.
	Requires map[string]string
	// Addons maps each add-on to its plugin's version constraint
	// (localcloud-io/cluster/addon/<name>).
	Addons map[string]string
	// Version is localcloud's own version.
	Version string
	// LockPath is localcloud.lock.
	LockPath string
}

// Host builds the registry host: the clouds' families and pack
// requirements, localcloud-io's signer trust, and localcloud's index
// trust. The user's dev overrides are loaded.
func Host(c Config) (*host.Host, error) {
	h := &host.Host{
		Name:      HostName,
		Version:   c.Version,
		Namespace: Namespace,
		LockPath:  c.LockPath,
		Stderr:    c.Stderr,
		Requires:  map[string]string{},
		Trust:     []host.Trust{host.DefaultTrust(Namespace)},
		IndexTrust: []host.Trust{{
			Namespace: Namespace,
			Issuer:    host.GitHubActionsIssuer,
			Identity:  IndexWorkflow,
		}},
	}
	for _, cloud := range slices.Sorted(maps.Keys(c.Requires)) {
		if err := pack.ValidCloud(cloud); err != nil {
			return nil, err
		}
		h.Families = append(h.Families, pack.Family(cloud))
		h.Requires[Address(cloud)] = c.Requires[cloud]
	}
	if len(c.Addons) > 0 {
		h.Families = append(h.Families, plugin.AddonFamily())
	}
	for _, name := range slices.Sorted(maps.Keys(c.Addons)) {
		h.Requires[config.AddonAddress(name)] = c.Addons[name]
	}
	if err := h.LoadDev(); err != nil {
		return nil, err
	}
	return h, nil
}

// Launcher launches packs.
type Launcher interface {
	// Launch starts cloud's pack. Close stops every pack it started.
	Launch(ctx context.Context, cloud string) (pack.Pack, error)
	Close()
}

// Registry launches packs resolved through a registry host.
type Registry struct {
	host *host.Host
	m    *launch.Manager
}

// NewRegistry returns a Launcher on h.
func NewRegistry(h *host.Host, stderr io.Writer) *Registry {
	return &Registry{
		host: h,
		m:    launch.New(launch.Options{Host: HostName, Stderr: stderr, Env: h.PluginEnv()}),
	}
}

// Launch implements Launcher: it resolves the pack (pinning it in the lock
// on first use, unless frozen), verifies and fetches it, and dials it.
func (r *Registry) Launch(ctx context.Context, cloud string) (pack.Pack, error) {
	path, err := r.host.Plugin(ctx, Address(cloud))
	if err != nil {
		return nil, fmt.Errorf("the %s pack: %w", cloud, err)
	}
	p, _, err := pack.Dial(ctx, r.m, cloud, path)
	if err != nil {
		return nil, fmt.Errorf("the %s pack: %w", cloud, err)
	}
	return p, nil
}

// Close implements Launcher.
func (r *Registry) Close() { r.m.Close() }

// Families are the families of clouds' packs, for a caller that checks an
// address against them.
func Families(clouds ...string) []family.Family {
	fams := make([]family.Family, 0, len(clouds))
	for _, c := range clouds {
		fams = append(fams, pack.Family(c))
	}
	return fams
}
