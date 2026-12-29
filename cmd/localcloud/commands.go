// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/blairham/cluster-providers/cluster"

	"github.com/localcloud-io/localcloud/internal/config"
	"github.com/localcloud-io/localcloud/internal/logs"
	"github.com/localcloud-io/localcloud/internal/runtime"
	"github.com/localcloud-io/localcloud/pack"
)

// setFlags collects -set key=value.
type setFlags map[string]string

func (s setFlags) String() string { return "" }

func (s setFlags) Set(v string) error {
	k, val, ok := strings.Cut(v, "=")
	if !ok || k == "" {
		return fmt.Errorf("%q is not key=value", v)
	}
	s[k] = val
	return nil
}

func (a *app) start(ctx context.Context, args []string) error {
	fs := a.flags("start")
	rt := fs.String("runtime", "", "where the cloud runs: kind (default) or docker")
	clusterName := fs.String("cluster", "", "the kind cluster (default localcloud)")
	services := fs.String(
		"services",
		"",
		"comma-separated services to run (default: the configuration's, else the pack's defaults)",
	)
	port := fs.Int("port", 0, "the port on this machine clients use (default: the cloud's well-known port)")
	sets := setFlags{}
	fs.Var(sets, "set", "a pack option, key=value (repeatable)")
	engines := fs.Bool("engines", false,
		"run the pack's real engines (on docker: mounts the Docker socket, root-equivalent on the Docker host)")
	hostPorts := fs.String("engines-host-ports", "",
		"the engines' host port pool on kind, such as 4510-4559, or none (mapped when localcloud makes the cluster)")
	nodePorts := fs.String("engines-node-ports", "",
		"the node ports the host pool maps to one for one, such as 30510-30559, or none")
	rest, err := parse(fs, args)
	if err != nil {
		return err
	}
	c, err := a.setup(rest)
	if err != nil {
		return err
	}
	if len(c.args) > 0 {
		return usagef("unexpected arguments %q", c.args)
	}
	s, err := a.settings(c)
	if err != nil {
		return err
	}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "runtime":
			s.Runtime = *rt
		case "cluster":
			s.Cluster = *clusterName
		case "services":
			s.Services = config.SplitList(*services)
		case "port":
			s.Port = *port
		case "engines":
			s.Engines = *engines
		case "engines-host-ports":
			s.EnginesHostPorts = *hostPorts
		case "engines-node-ports":
			s.EnginesNodePorts = *nodePorts
		}
	})
	maps.Copy(s.Options, sets)
	if verr := s.Validate(); verr != nil {
		return usagef("%v", verr)
	}
	addonList, plugins := c.loaded.Addons(), c.loaded.Plugins()
	if len(addonList) > 0 && s.Runtime != config.RuntimeKind {
		return usagef("%s lists add-ons, which need a Kubernetes cluster: runtime kind", config.ProjectFile)
	}
	if aerr := config.CheckAddons(addonList, plugins); aerr != nil {
		return aerr
	}
	opts, err := options(c.cloud, s)
	if err != nil {
		return usagef("%v", err)
	}
	if prev, ok := c.state.Clouds[c.cloud]; ok && (prev.Runtime != s.Runtime || prev.Cluster != clusterOf(s)) {
		return fmt.Errorf("%s already runs on %s: run `%s stop` first", c.cloud, prev.Target, a.stopCmd(c.cloud))
	}
	t := runtime.Target{Runtime: s.Runtime, Cluster: clusterOf(s)}
	var pool *config.Pool
	if s.Runtime == config.RuntimeKind {
		if t.Ports, err = a.ports(c, s); err != nil {
			return usagef("%v", err)
		}
		if pool, err = enginePool(c.cloud, s); err != nil {
			return usagef("%v", err)
		}
	}
	say(a.stderr, "%s: starting %s on %s", a.name, c.cloud, t)
	sess, created, err := a.sessions.Open(ctx, t, true)
	if err != nil {
		return err
	}
	defer sess.Close() //nolint:errcheck // the command's result is what matters
	rec := runtime.Record{Target: t, Options: opts, Pack: s.Pack, CreatedCluster: created}
	if created {
		rec.EnginePool = poolString(pool)
	}
	// Whether localcloud made the cluster, and the pool it was made with,
	// are the cluster's, whichever cloud started first.
	for _, prev := range c.state.Clouds {
		if prev.Runtime == t.Runtime && prev.Cluster == t.Cluster {
			rec.CreatedCluster = rec.CreatedCluster || prev.CreatedCluster
			rec.EnginePool = or(rec.EnginePool, prev.EnginePool)
		}
	}
	if !created && s.Engines && t.Runtime == config.RuntimeKind && rec.EnginePool != poolString(pool) {
		say(a.stderr, "%s: %s", a.name, poolNotice(t, rec.EnginePool))
	}
	// The add-ons an earlier start installed stay localcloud's: this
	// cloud's, and those a stopped cloud left on the cluster. A cluster
	// made now holds none.
	kept := c.state.Take(t)
	var prev runtime.Owned
	if !created {
		prev = runtime.OwnedOf(c.state.Clouds[c.cloud]).Merge(kept)
	}
	rec.Addons, rec.Plugins = prev.Addons, prev.Plugins
	// Recorded before the install, so stop cleans up after a failed one.
	c.state.Clouds[c.cloud] = rec
	if err := c.state.Save(); err != nil {
		return err
	}
	err = a.withPack(ctx, c, func(p pack.Pack) error {
		st, err := p.Install(ctx, sess, pack.Request{Services: s.Services, Options: rec.Options})
		if err != nil {
			return err
		}
		say(a.stdout, "%s is running %d services on %s at %s", c.cloud, len(st.Services), t, endpoint(st))
		return nil
	})
	if err != nil {
		return err
	}
	if len(addonList) > 0 {
		installed, err := a.installAddons(ctx, c, s, sess, addonList, plugins)
		rec.Addons, rec.Plugins = ownedAddons(rec, addonList, plugins, installed)
		c.state.Clouds[c.cloud] = rec
		if serr := c.state.Save(); serr != nil {
			return errors.Join(err, serr)
		}
		if err != nil {
			return err
		}
	}
	say(a.stdout, "point its tools at it: eval \"$(%s)\"", a.cmdLine("env", c.cloud))
	return nil
}

// installAddons installs the configuration's add-ons after the pack and
// returns the ones it installed (not on the cluster before).
func (a *app) installAddons(
	ctx context.Context,
	c *cmdCtx,
	s config.Settings,
	sess cluster.Session,
	list []config.Addon,
	plugins map[string]string,
) ([]string, error) {
	inst, err := a.addons(c.loaded, map[string]string{c.cloud: s.Pack}, plugins)
	if err != nil {
		return nil, err
	}
	defer inst.Close()
	names := addonNames(list)
	say(a.stderr, "%s: installing add-ons %s", a.name, strings.Join(names, ", "))
	installed, err := inst.Install(ctx, sess, list)
	if err != nil {
		return installed, err
	}
	say(a.stdout, "add-ons ready: %s", strings.Join(names, ", "))
	if found := slices.DeleteFunc(slices.Clone(names), func(n string) bool {
		return slices.Contains(installed, n) || slices.ContainsFunc(c.state.Clouds[c.cloud].Addons,
			func(b config.Addon) bool { return b.Name == n })
	}); len(found) > 0 {
		say(a.stdout, "already on the cluster, so left to whoever installed them: %s", strings.Join(found, ", "))
	}
	return installed, nil
}

// ownedAddons are the add-ons and plugin constraints a start records as
// localcloud's: those an earlier start installed (with the configuration's
// options and pin when it still lists them), then those this one installed.
// An add-on that was on the cluster before localcloud installed it is
// never among them, so stop -v leaves it.
func ownedAddons(
	prev runtime.Record,
	list []config.Addon,
	plugins map[string]string,
	installed []string,
) ([]config.Addon, map[string]string) {
	var out []config.Addon
	pins := map[string]string{}
	listed := func(name string) (config.Addon, bool) {
		i := slices.IndexFunc(list, func(b config.Addon) bool { return b.Name == name })
		if i < 0 {
			return config.Addon{}, false
		}
		return list[i], true
	}
	for _, ad := range prev.Addons {
		if cur, ok := listed(ad.Name); ok {
			out = append(out, cur)
			pins[ad.Name] = plugins[ad.Name]
			continue
		}
		out = append(out, ad)
		if v, ok := prev.Plugins[ad.Name]; ok {
			pins[ad.Name] = v
		}
	}
	for _, name := range installed {
		cur, ok := listed(name)
		if !ok || slices.ContainsFunc(out, func(b config.Addon) bool { return b.Name == name }) {
			continue
		}
		out = append(out, cur)
		pins[name] = plugins[name]
	}
	if len(pins) == 0 {
		pins = nil
	}
	return out, pins
}

// poolString is a pool as a record keeps it.
func poolString(p *config.Pool) string {
	if p == nil {
		return config.NoPool
	}
	return p.String()
}

// poolNotice says what a kind cluster maps for engines when it is not the
// pool the settings ask for: kind cannot add ports to a cluster.
func poolNotice(t runtime.Target, recorded string) string {
	switch recorded {
	case "":
		return fmt.Sprintf("%s existed before localcloud started it, so its engine port pool is unknown: kind "+
			"cannot add ports to a cluster, so delete it and start again to map the pool", t)
	case config.NoPool:
		return fmt.Sprintf("%s was made with no engine port pool: kind cannot add ports to a cluster, so engines "+
			"are reached in the cluster only (delete it and start again to map the pool)", t)
	}
	return fmt.Sprintf("%s keeps the engine port pool it was made with (%s): kind cannot add ports to a cluster, "+
		"so delete it and start again to map another", t, poolLine(recorded))
}

// poolLine is a recorded pool for people: "host 4510-4559 -> node 30510-30559".
func poolLine(recorded string) string {
	host, node, ok := strings.Cut(recorded, ":")
	if !ok {
		return recorded
	}
	return "host " + host + " -> node " + node
}

// cmdLine is how the user runs verb for cloud with this command name.
func (a *app) cmdLine(verb, cloud string) string {
	if a.cloud != "" {
		return a.name + " " + verb
	}
	return a.name + " " + verb + " " + cloud
}

func (a *app) stopCmd(cloud string) string { return a.cmdLine("stop", cloud) }

func (a *app) stop(ctx context.Context, args []string) error {
	fs := a.flags("stop")
	keep := fs.Bool("keep-cluster", false, "keep the kind cluster even when localcloud made it")
	withAddons := fs.Bool(
		"v",
		false,
		"also uninstall the add-ons localcloud installed (never one already on the cluster), and their state",
	)
	rest, err := parse(fs, args)
	if err != nil {
		return err
	}
	c, err := a.setup(rest)
	if err != nil {
		return err
	}
	if len(c.args) > 0 {
		return usagef("unexpected arguments %q", c.args)
	}
	r, recorded, err := a.target(c)
	if err != nil {
		return err
	}
	sess, _, err := a.sessions.Open(ctx, r.Target, false)
	switch {
	case errors.Is(err, runtime.ErrNotRunning):
		say(a.stdout, "%s is not running", c.cloud)
	case err != nil:
		return err
	default:
		// localcloud's add-ons on the cluster: this cloud's, and any a
		// stopped cloud left there.
		owned := runtime.OwnedOf(r).Merge(c.state.KeptAddons[r.Key()])
		removed := false
		if *withAddons {
			if removed, err = a.uninstallAddons(ctx, c, sess, r, owned); err != nil {
				_ = sess.Close() //nolint:errcheck // the uninstall's result is what matters
				return err
			}
		}
		deleted, err := a.uninstall(ctx, c, sess, r, recorded, *keep)
		if err != nil {
			return err
		}
		// Add-ons left on a cluster that stays are still localcloud's.
		c.state.Take(r.Target)
		if !removed && !deleted {
			c.state.Keep(r.Target, owned)
		}
		if !recorded {
			return c.state.Save()
		}
	}
	if recorded {
		delete(c.state.Clouds, c.cloud)
		return c.state.Save()
	}
	return nil
}

// uninstallAddons is stop -v's: the add-ons start recorded as installed by
// localcloud (never one that was on the cluster before), last first,
// before the pack, unless another cloud still runs on the cluster.
func (a *app) uninstallAddons(
	ctx context.Context,
	c *cmdCtx,
	sess cluster.Session,
	r runtime.Record,
	owned runtime.Owned,
) (bool, error) {
	if len(owned.Addons) == 0 {
		return true, nil
	}
	if c.state.Shares(c.cloud, r.Target) {
		say(a.stderr, "%s: kept the add-ons: another cloud runs on %s", a.name, r.Target)
		return false, nil
	}
	plugins := c.loaded.Plugins()
	maps.Copy(plugins, owned.Plugins)
	constraint := r.Pack
	if constraint == "" {
		s, err := a.settings(c)
		if err != nil {
			return false, err
		}
		constraint = s.Pack
	}
	inst, err := a.addons(c.loaded, map[string]string{c.cloud: constraint}, plugins)
	if err != nil {
		return false, err
	}
	defer inst.Close()
	if err := inst.Uninstall(ctx, sess, owned.Addons); err != nil {
		return false, err
	}
	say(a.stdout, "add-ons uninstalled: %s", strings.Join(addonNames(owned.Addons), ", "))
	return true, nil
}

// uninstall is stop's work on a running cloud: the pack's Uninstall, then
// the kind cluster when localcloud made it and no other cloud runs there.
// Without a record (the state was lost), the provider deletes only a
// cluster that carries localcloud's owner mark. It reports whether it
// deleted the cluster.
func (a *app) uninstall(
	ctx context.Context,
	c *cmdCtx,
	sess cluster.Session,
	r runtime.Record,
	recorded, keep bool,
) (bool, error) {
	err := a.withPack(ctx, c, func(p pack.Pack) error { return p.Uninstall(ctx, sess) })
	_ = sess.Close() //nolint:errcheck // the uninstall's result is what matters
	if err != nil {
		return false, err
	}
	say(a.stdout, "%s stopped", c.cloud)
	if r.Runtime != config.RuntimeKind || keep || c.state.Shares(c.cloud, r.Target) ||
		(!r.CreatedCluster && recorded) {
		return false, nil
	}
	err = a.sessions.Delete(ctx, r.Target)
	switch {
	case err == nil:
		say(a.stdout, "deleted %s", r.Target)
		return true, nil
	case !recorded && errors.Is(err, cluster.ErrNotOwned):
		say(a.stderr, "%s: kept %s: localcloud did not make it", a.name, r.Target)
		return false, nil
	default:
		return false, err
	}
}

func (a *app) status(ctx context.Context, args []string) error {
	fs := a.flags("status")
	asJSON := fs.Bool("json", false, "print the status as JSON")
	rest, err := parse(fs, args)
	if err != nil {
		return err
	}
	c, err := a.setup(rest)
	if err != nil {
		return err
	}
	return a.withSessionAndPack(ctx, c, func(sess cluster.Session, r runtime.Record, p pack.Pack) error {
		st, err := p.Status(ctx, sess)
		if err != nil {
			return err
		}
		if *asJSON {
			enc := json.NewEncoder(a.stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(struct {
				Cloud      string `json:"cloud"`
				Runtime    string `json:"runtime"`
				Cluster    string `json:"cluster,omitempty"`
				EnginePool string `json:"enginePool,omitempty"`
				pack.Status
				Addons []string `json:"addons,omitempty"`
			}{
				Status: st, Cloud: c.cloud, Runtime: r.Runtime, Cluster: r.Cluster,
				EnginePool: r.EnginePool, Addons: addonNames(r.Addons),
			})
		}
		if len(st.Services) == 0 {
			say(a.stdout, "%s is not running on %s", c.cloud, r.Target)
			return errQuiet
		}
		say(a.stdout, "%s on %s", c.cloud, r.Target)
		tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
		say(tw, "SERVICE\tREADY\tENDPOINT\tMESSAGE")
		for _, s := range st.Services {
			say(tw, "%s\t%t\t%s\t%s", s.Name, s.Ready, s.Endpoint, s.Message)
		}
		if err := tw.Flush(); err != nil {
			return err
		}
		if r.Runtime == config.RuntimeKind {
			say(a.stdout, "engine ports: %s", enginePoolStatus(r))
		}
		if names := addonNames(r.Addons); len(names) > 0 {
			say(a.stdout, "add-ons localcloud installed: %s", strings.Join(names, ", "))
		}
		return nil
	})
}

// enginePoolStatus is status's line on the pool a kind cluster maps.
func enginePoolStatus(r runtime.Record) string {
	switch r.EnginePool {
	case "":
		return "unknown: localcloud did not make " + r.String() +
			" (kind cannot add ports to a cluster that exists; delete it and start again to map the pool)"
	case config.NoPool:
		return "none (the cluster was made without a pool; kind cannot add ports to a cluster that exists)"
	}
	return poolLine(r.EnginePool)
}

func addonNames(list []config.Addon) []string {
	names := make([]string, 0, len(list))
	for _, ad := range list {
		names = append(names, ad.Name)
	}
	return names
}

func (a *app) logs(ctx context.Context, args []string) error {
	fs := a.flags("logs")
	follow := fs.Bool("f", false, "keep printing new lines")
	tail := fs.Int("tail", 0, "print only the last N lines of each workload")
	rest, err := parse(fs, args)
	if err != nil {
		return err
	}
	c, err := a.setup(rest)
	if err != nil {
		return err
	}
	sess, r, err := a.open(ctx, c)
	if errors.Is(err, runtime.ErrNotRunning) {
		say(a.stderr, "%s: %s is not running (%v)", a.name, c.cloud, err)
		return errQuiet
	}
	if err != nil {
		return err
	}
	defer sess.Close() //nolint:errcheck // read-only
	err = logs.Print(ctx, sess, logs.Options{Owner: runtime.Owner, Follow: *follow, Tail: *tail}, a.stdout)
	if errors.Is(err, logs.ErrNone) {
		return fmt.Errorf("%s: %w", r.Target, err)
	}
	if ctx.Err() != nil {
		return nil // interrupted while following
	}
	return err
}

func (a *app) reset(ctx context.Context, args []string) error {
	rest, err := parse(a.flags("reset"), args)
	if err != nil {
		return err
	}
	c, err := a.setup(rest)
	if err != nil {
		return err
	}
	return a.withSessionAndPack(ctx, c, func(sess cluster.Session, _ runtime.Record, p pack.Pack) error {
		if err := p.Reset(ctx, sess, c.args); err != nil {
			return err
		}
		if len(c.args) == 0 {
			say(a.stdout, "every %s resource is discarded", c.cloud)
		} else {
			say(a.stdout, "reset: %s", strings.Join(c.args, ", "))
		}
		return nil
	})
}

func (a *app) envCmd(ctx context.Context, args []string) error {
	rest, err := parse(a.flags("env"), args)
	if err != nil {
		return err
	}
	c, err := a.setup(rest)
	if err != nil {
		return err
	}
	return a.withSessionAndPack(ctx, c, func(sess cluster.Session, _ runtime.Record, p pack.Pack) error {
		acc, err := p.Access(ctx, sess)
		if err != nil {
			return err
		}
		for _, k := range slices.Sorted(maps.Keys(acc.Env)) {
			say(a.stdout, "export %s=%s", k, shellQuote(acc.Env[k]))
		}
		return nil
	})
}

func (a *app) services(ctx context.Context, args []string) error {
	rest, err := parse(a.flags(cmdServices), args)
	if err != nil {
		return err
	}
	c, err := a.setup(rest)
	if err != nil {
		return err
	}
	return a.withPack(ctx, c, func(p pack.Pack) error {
		info, err := p.Info(ctx)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
		say(tw, "SERVICE\tDEFAULT\tDESCRIPTION")
		for _, s := range info.Services {
			say(tw, "%s\t%t\t%s", s.Name, s.Default, s.Description)
		}
		return tw.Flush()
	})
}

func (a *app) enable(ctx context.Context, args []string) error {
	return a.change(ctx, cmdEnable, args)
}

func (a *app) disable(ctx context.Context, args []string) error {
	return a.change(ctx, cmdDisable, args)
}

// change is enable and disable: an Install of the services that run, with
// the named ones added or removed, and start's options, so the pack turns
// them on and off in place.
func (a *app) change(ctx context.Context, verb string, args []string) error {
	rest, err := parse(a.flags(verb), args)
	if err != nil {
		return err
	}
	c, err := a.setup(rest)
	if err != nil {
		return err
	}
	if len(c.args) == 0 {
		return usagef("name the services (see `%s`)", a.cmdLine(cmdServices, c.cloud))
	}
	return a.withSessionAndPack(ctx, c, func(sess cluster.Session, r runtime.Record, p pack.Pack) error {
		st, err := p.Status(ctx, sess)
		if err != nil {
			return err
		}
		if len(st.Services) == 0 {
			say(a.stderr, "%s: %s is not running: run `%s`", a.name, c.cloud, a.cmdLine("start", c.cloud))
			return errQuiet
		}
		names := st.Names()
		for _, n := range c.args {
			i := slices.Index(names, n)
			switch {
			case verb == cmdEnable && i < 0:
				names = append(names, n)
			case verb == cmdDisable && i >= 0:
				names = slices.Delete(names, i, i+1)
			}
		}
		if len(names) == 0 {
			return usagef("that would leave no service running: run `%s` instead", a.stopCmd(c.cloud))
		}
		st, err = p.Install(ctx, sess, pack.Request{Services: names, Options: r.Options})
		if err != nil {
			return err
		}
		say(a.stdout, "running: %s", strings.Join(st.Names(), ", "))
		return nil
	})
}

func (a *app) console(ctx context.Context, args []string) error {
	fs := a.flags("console")
	open := fs.Bool("open", false, "open it in a browser")
	rest, err := parse(fs, args)
	if err != nil {
		return err
	}
	c, err := a.setup(rest)
	if err != nil {
		return err
	}
	return a.withSessionAndPack(ctx, c, func(sess cluster.Session, _ runtime.Record, p pack.Pack) error {
		st, err := p.Status(ctx, sess)
		if err != nil {
			return err
		}
		url := endpoint(st)
		if url == "" {
			say(a.stderr, "%s: %s is not running: run `%s`", a.name, c.cloud, a.cmdLine("start", c.cloud))
			return errQuiet
		}
		say(a.stdout, "%s", url)
		if *open {
			return a.openURL(ctx, url)
		}
		return nil
	})
}

func (a *app) version(_ context.Context, args []string) error {
	if _, err := parse(a.flags(cmdVersion), args); err != nil {
		return err
	}
	say(a.stdout, "%s %s", a.name, Version)
	return nil
}
