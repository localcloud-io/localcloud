// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/blairham/cluster-providers/cluster"
	"github.com/blairham/cluster-providers/kind"

	"github.com/localcloud-io/localcloud/internal/config"
	"github.com/localcloud-io/localcloud/internal/runtime"
	"github.com/localcloud-io/localcloud/pack"
)

// cmdCtx is what a command that acts on one cloud works from.
type cmdCtx struct {
	loaded *config.Loaded
	state  *runtime.State
	cloud  string
	args   []string // the arguments after the cloud
}

// setup loads the configuration and the state, and picks the cloud: an
// alias's own; else the first argument, which may be left out when the
// configuration and the state know exactly one cloud.
func (a *app) setup(args []string) (*cmdCtx, error) {
	l, err := config.Load(a.dir, a.env)
	if err != nil {
		return nil, err
	}
	st, err := runtime.LoadState(a.stateDir)
	if err != nil {
		return nil, err
	}
	c := &cmdCtx{loaded: l, state: st, args: args}
	if a.cloud != "" {
		c.cloud = a.cloud
		if err := applyLegacy(l, a.cloud, a.dir, a.env); err != nil {
			return nil, err
		}
	} else {
		known := l.Clouds()
		for name := range st.Clouds {
			if !slices.Contains(known, name) {
				known = append(known, name)
			}
		}
		switch {
		case len(args) > 0 && (len(known) != 1 || args[0] == known[0]):
			c.cloud, c.args = args[0], args[1:]
		case len(known) == 1:
			c.cloud = known[0]
		default:
			return nil, usagef("name a cloud, such as aws")
		}
	}
	if err := pack.ValidCloud(c.cloud); err != nil {
		return nil, usagef("%v", err)
	}
	for _, n := range l.Notices {
		say(a.stderr, "%s: %s", a.name, n)
	}
	return c, nil
}

// settings are the cloud's settings from the files and the variables:
// localcloud's over an alias's legacy ones.
func (a *app) settings(c *cmdCtx) (config.Settings, error) {
	s := c.loaded.Settings(c.cloud)
	if a.cloud != "" {
		if err := applyLegacyEnv(&s, c.cloud, a.env); err != nil {
			return s, err
		}
	}
	if err := s.ApplyEnv(a.env, config.EnvPrefix); err != nil {
		return s, err
	}
	s.Defaults()
	if err := s.Validate(); err != nil {
		return s, err
	}
	return s, nil
}

// target is where the cloud runs: where start recorded it, else where
// the configuration says it would run.
func (a *app) target(c *cmdCtx) (runtime.Record, bool, error) {
	if r, ok := c.state.Clouds[c.cloud]; ok {
		return r, true, nil
	}
	s, err := a.settings(c)
	if err != nil {
		return runtime.Record{}, false, err
	}
	return runtime.Record{Target: runtime.Target{Runtime: s.Runtime, Cluster: clusterOf(s)}}, false, nil
}

func clusterOf(s config.Settings) string {
	if s.Runtime == config.RuntimeKind {
		return s.Cluster
	}
	return ""
}

// open opens the session the cloud runs on, without making anything.
func (a *app) open(ctx context.Context, c *cmdCtx) (cluster.Session, runtime.Record, error) {
	r, _, err := a.target(c)
	if err != nil {
		return nil, r, err
	}
	s, _, err := a.sessions.Open(ctx, r.Target, false)
	return s, r, err
}

// withPack launches the cloud's pack, runs f with it and stops it.
func (a *app) withPack(ctx context.Context, c *cmdCtx, f func(pack.Pack) error) error {
	s, err := a.settings(c)
	if err != nil {
		return err
	}
	l, err := a.launch(c.loaded, map[string]string{c.cloud: s.Pack})
	if err != nil {
		return err
	}
	defer l.Close()
	p, err := l.Launch(ctx, c.cloud)
	if err != nil {
		return err
	}
	return f(p)
}

// withSessionAndPack opens the cloud's session and its pack. A cloud that
// is not running is reported as such, with errQuiet.
func (a *app) withSessionAndPack(
	ctx context.Context,
	c *cmdCtx,
	f func(cluster.Session, runtime.Record, pack.Pack) error,
) error {
	sess, r, err := a.open(ctx, c)
	if errors.Is(err, runtime.ErrNotRunning) {
		say(a.stderr, "%s: %s is not running (%v)", a.name, c.cloud, err)
		return errQuiet
	}
	if err != nil {
		return err
	}
	defer sess.Close() //nolint:errcheck // the command's result is what matters
	return a.withPack(ctx, c, func(p pack.Pack) error { return f(sess, r, p) })
}

// ports are the ports a kind cluster made now publishes: each configured
// cloud's port and engines' pool, and this one's, so a cloud started later
// on the same cluster, or engines turned on later, are reachable too (kind
// cannot add a port to a cluster that exists). Two mappings of one host or
// node port are an error.
func (a *app) ports(c *cmdCtx, s config.Settings) ([]kind.Port, error) {
	clouds := c.loaded.Clouds()
	if !slices.Contains(clouds, c.cloud) {
		clouds = append(clouds, c.cloud)
	}
	var out []kind.Port
	for _, name := range clouds {
		cs := s
		if name != c.cloud {
			cs = c.loaded.Settings(name)
		}
		host, node := portsOf(name, cs)
		if host > 0 && node > 0 {
			out = append(out, kind.Port{HostPort: host, ContainerPort: node})
		}
		pool, err := enginePool(name, cs)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if pool != nil {
			for i := range pool.Host.Size() {
				out = append(out, kind.Port{HostPort: pool.Host.First + i, ContainerPort: pool.Node.First + i})
			}
		}
	}
	hosts, nodes := map[int]bool{}, map[int]bool{}
	for _, p := range out {
		if hosts[p.HostPort] {
			return nil, fmt.Errorf("host port %d is mapped twice: move a cloud's port or engines' pool", p.HostPort)
		}
		if nodes[p.ContainerPort] {
			return nil, fmt.Errorf("node port %d is mapped twice: move a cloud's node-port or engines' pool",
				p.ContainerPort)
		}
		hosts[p.HostPort], nodes[p.ContainerPort] = true, true
	}
	return out, nil
}

// enginePool is a cloud's engines' port pool on kind: the settings', each
// range else the cloud's well-known one; nil when it has none.
func enginePool(cloud string, s config.Settings) (*config.Pool, error) {
	wk := wellKnown[cloud]
	host, node := s.EnginesHostPorts, s.EnginesNodePorts
	if host == "" && node == "" && wk.engineHost == "" {
		return nil, nil //nolint:nilnil // a cloud with no pool
	}
	host, node = or(host, wk.engineHost), or(node, wk.engineNode)
	if host == "" || node == "" {
		return nil, fmt.Errorf("engine ports: set both the host ports (%q) and the node ports (%q)", host, node)
	}
	return config.ParsePool(host, node)
}

// defaultPool reports whether p is the cloud's well-known pool, which its
// pack assumes without being told.
func defaultPool(cloud string, p *config.Pool) bool {
	wk := wellKnown[cloud]
	return p != nil && wk.engineHost != "" && p.Host.String() == wk.engineHost && p.Node.String() == wk.engineNode
}

func or(s, def string) string {
	if s != "" {
		return s
	}
	return def
}

// portsOf is a cloud's host port and node port: the settings', else its
// well-known ones.
func portsOf(cloud string, s config.Settings) (host, node int) {
	wk := wellKnown[cloud]
	host, node = s.Port, wk.nodePort
	if host == 0 {
		host = wk.port
	}
	if v, ok := s.Options["node-port"]; ok {
		if p, err := config.ParsePort(v); err == nil {
			node = p
		}
	}
	return host, node
}

// The pack options localcloud sets itself, beside the port ones.
const (
	optEngines          = "engines"
	optEnginesHostPorts = "engines-host-ports"
	optEnginesNodePorts = "engines-node-ports"
)

// options are the pack options start installs with: the configuration's,
// plus the port and, on kind, the node port the cluster maps it to;
// engines=true when engines are on, and on kind a pool other than the
// cloud's well-known one, which the pack must then be told.
func options(cloud string, s config.Settings) (map[string]string, error) {
	opts := maps.Clone(s.Options)
	if opts == nil {
		opts = map[string]string{}
	}
	host, node := portsOf(cloud, s)
	if host > 0 {
		opts["port"] = strconv.Itoa(host)
	}
	if s.Runtime == config.RuntimeKind && node > 0 {
		opts["node-port"] = strconv.Itoa(node)
	} else {
		delete(opts, "node-port")
	}
	if s.Engines {
		opts[optEngines] = "true"
	}
	if s.Engines && s.Runtime == config.RuntimeKind {
		pool, err := enginePool(cloud, s)
		if err != nil {
			return nil, err
		}
		if pool != nil && !defaultPool(cloud, pool) {
			opts[optEnginesHostPorts] = pool.Host.String()
			opts[optEnginesNodePorts] = pool.Node.String()
		}
	}
	return opts, nil
}

// endpoint is the first endpoint st lists.
func endpoint(st pack.Status) string {
	for _, s := range st.Services {
		if s.Endpoint != "" {
			return s.Endpoint
		}
	}
	return ""
}

// shellQuote quotes v for a POSIX shell.
func shellQuote(v string) string {
	return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'"
}
