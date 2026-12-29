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
		}
	})
	maps.Copy(s.Options, sets)
	if verr := s.Validate(); verr != nil {
		return usagef("%v", verr)
	}
	if prev, ok := c.state.Clouds[c.cloud]; ok && (prev.Runtime != s.Runtime || prev.Cluster != clusterOf(s)) {
		return fmt.Errorf("%s already runs on %s: run `%s stop` first", c.cloud, prev.Target, a.stopCmd(c.cloud))
	}
	t := runtime.Target{Runtime: s.Runtime, Cluster: clusterOf(s)}
	if s.Runtime == config.RuntimeKind {
		t.Ports = a.ports(c, s)
	}
	say(a.stderr, "%s: starting %s on %s", a.name, c.cloud, t)
	sess, created, err := a.sessions.Open(ctx, t, true)
	if err != nil {
		return err
	}
	defer sess.Close() //nolint:errcheck // the command's result is what matters
	rec := runtime.Record{Target: t, Options: options(c.cloud, s), Pack: s.Pack, CreatedCluster: created}
	// Whether localcloud made the cluster is the cluster's, whichever cloud
	// started first.
	for _, prev := range c.state.Clouds {
		if prev.Runtime == t.Runtime && prev.Cluster == t.Cluster {
			rec.CreatedCluster = rec.CreatedCluster || prev.CreatedCluster
		}
	}
	// Recorded before the install, so stop cleans up after a failed one.
	c.state.Clouds[c.cloud] = rec
	if err := c.state.Save(); err != nil {
		return err
	}
	return a.withPack(ctx, c, func(p pack.Pack) error {
		st, err := p.Install(ctx, sess, pack.Request{Services: s.Services, Options: rec.Options})
		if err != nil {
			return err
		}
		say(a.stdout, "%s is running %d services on %s at %s", c.cloud, len(st.Services), t, endpoint(st))
		say(a.stdout, "point its tools at it: eval \"$(%s)\"", a.cmdLine("env", c.cloud))
		return nil
	})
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
		if err := a.uninstall(ctx, c, sess, r, recorded, *keep); err != nil {
			return err
		}
	}
	if recorded {
		delete(c.state.Clouds, c.cloud)
		return c.state.Save()
	}
	return nil
}

// uninstall is stop's work on a running cloud: the pack's Uninstall, then
// the kind cluster when localcloud made it and no other cloud runs there.
// Without a record (the state was lost), the provider deletes only a
// cluster that carries localcloud's owner mark.
func (a *app) uninstall(
	ctx context.Context,
	c *cmdCtx,
	sess cluster.Session,
	r runtime.Record,
	recorded, keep bool,
) error {
	err := a.withPack(ctx, c, func(p pack.Pack) error { return p.Uninstall(ctx, sess) })
	_ = sess.Close() //nolint:errcheck // the uninstall's result is what matters
	if err != nil {
		return err
	}
	say(a.stdout, "%s stopped", c.cloud)
	if r.Runtime != config.RuntimeKind || keep || c.state.Shares(c.cloud, r.Target) ||
		(!r.CreatedCluster && recorded) {
		return nil
	}
	err = a.sessions.Delete(ctx, r.Target)
	switch {
	case err == nil:
		say(a.stdout, "deleted %s", r.Target)
	case !recorded && errors.Is(err, cluster.ErrNotOwned):
		say(a.stderr, "%s: kept %s: localcloud did not make it", a.name, r.Target)
	default:
		return err
	}
	return nil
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
				Cloud   string `json:"cloud"`
				Runtime string `json:"runtime"`
				Cluster string `json:"cluster,omitempty"`
				pack.Status
			}{Status: st, Cloud: c.cloud, Runtime: r.Runtime, Cluster: r.Cluster})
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
		return tw.Flush()
	})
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
