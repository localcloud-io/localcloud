// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Command localcloud runs clouds on this machine as cloud packs: signed
// registry plugins (localcloud-io/cloud/<cloud>/pack) that install a
// cloud's emulated services on a kind cluster localcloud makes, or on this
// machine's Docker daemon. Run as localaws (a symlink), it is localcloud
// with the AWS pack chosen.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"syscall"

	"github.com/localcloud-io/localcloud/internal/addons"
	"github.com/localcloud-io/localcloud/internal/config"
	"github.com/localcloud-io/localcloud/internal/packs"
	"github.com/localcloud-io/localcloud/internal/runtime"
)

// Version is set at build time.
var Version = "dev"

func main() {
	a, err := newApp(os.Args[0], os.Stdout, os.Stderr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "localcloud:", err) //nolint:errcheck // nowhere else to report it
		os.Exit(1)
	}
	os.Exit(a.run(os.Args[1:]))
}

// app is one run of the command line, with everything it reaches outside
// the process passed in, so tests replace it.
type app struct {
	stdout, stderr io.Writer
	sessions       runtime.Sessions
	env            config.Env
	launch         func(l *config.Loaded, requires map[string]string) (packs.Launcher, error)
	// addons returns the add-on installer, on a plugin host that requires
	// the packs (requires) and the add-ons' plugins (plugins, by name).
	addons  func(l *config.Loaded, requires, plugins map[string]string) (addons.Installer, error)
	openURL func(context.Context, string) error
	// name is the command as typed (localcloud, or an alias such as
	// localaws), and cloud the cloud an alias chooses.
	name, cloud string
	dir         string
	stateDir    string
}

func newApp(argv0 string, stdout, stderr io.Writer) (*app, error) {
	name := filepath.Base(argv0)
	name = strings.TrimSuffix(name, ".exe")
	dir, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	state, err := config.XDGStateHome(os.Getenv)
	if err != nil {
		return nil, err
	}
	state = filepath.Join(state, config.Dir)
	a := &app{
		stdout: stdout, stderr: stderr, env: os.Getenv,
		name: name, cloud: aliases[name], dir: dir, stateDir: state,
		sessions: &runtime.Providers{StateDir: state, Env: os.Environ()},
		openURL:  openBrowser,
	}
	if _, ok := aliases[name]; !ok {
		a.name = "localcloud"
	}
	a.launch = func(l *config.Loaded, requires map[string]string) (packs.Launcher, error) {
		h, err := packs.Host(packs.Config{
			Stderr: a.stderr, Requires: requires, Version: Version, LockPath: l.LockPath(),
		})
		if err != nil {
			return nil, err
		}
		return packs.NewRegistry(h, a.stderr), nil
	}
	a.addons = func(l *config.Loaded, requires, plugins map[string]string) (addons.Installer, error) {
		h, err := packs.Host(packs.Config{
			Stderr: a.stderr, Requires: requires, Addons: plugins, Version: Version, LockPath: l.LockPath(),
		})
		if err != nil {
			return nil, err
		}
		return addons.New(addons.Options{
			Plugins: h, Stderr: a.stderr, Owner: runtime.Owner, Env: h.PluginEnv(),
			StateDir: filepath.Join(state, "addons"),
		})
	}
	return a, nil
}

// say writes a line; a failed write to the terminal has nowhere to be
// reported, so it is dropped.
func say(w io.Writer, format string, a ...any) {
	_, _ = fmt.Fprintf(w, format+"\n", a...) //nolint:errcheck // see above
}

// usageError is a mistake on the command line: exit status 2.
type usageError struct{ msg string }

func (e *usageError) Error() string { return e.msg }

func usagef(format string, a ...any) error { return &usageError{msg: fmt.Sprintf(format, a...)} }

// command is one subcommand.
type command struct {
	run      func(a *app, ctx context.Context, args []string) error
	args     string // the arguments after the flags, for the usage
	synopsis string
	cloud    bool // takes a cloud (localcloud's first argument; an alias's own)
}

// The command names other code refers to.
const (
	cmdServices = "services"
	cmdEnable   = "enable"
	cmdDisable  = "disable"
	cmdPlugin   = "plugin"
	cmdVersion  = "version"
)

var commands = map[string]command{
	"start": {run: (*app).start, cloud: true, args: "[flags]", synopsis: "run the cloud's services"},
	"stop": {
		run:      (*app).stop,
		cloud:    true,
		args:     "[-keep-cluster] [-v]",
		synopsis: "remove them (-v: and the add-ons), and the kind cluster localcloud made for them",
	},
	"status": {
		run:      (*app).status,
		cloud:    true,
		args:     "[-json]",
		synopsis: "list the services that run and whether each is ready",
	},
	"logs": {run: (*app).logs, cloud: true, args: "[-f] [-tail N]", synopsis: "print what the services log"},
	"reset": {
		run:      (*app).reset,
		cloud:    true,
		args:     "[service...]",
		synopsis: "discard every resource (or only the named services')",
	},
	"env":       {run: (*app).envCmd, cloud: true, synopsis: "print the environment that points the cloud's tools at it"},
	cmdServices: {run: (*app).services, cloud: true, synopsis: "list the services the cloud's pack offers"},
	cmdEnable:   {run: (*app).enable, cloud: true, args: "<service>...", synopsis: "start services, with no restart"},
	cmdDisable: {
		run:      (*app).disable,
		cloud:    true,
		args:     "<service>...",
		synopsis: "stop services, discarding their state",
	},
	"console": {
		run:      (*app).console,
		cloud:    true,
		args:     "[-open]",
		synopsis: "print (or open) the cloud's endpoint, where a browser finds its console",
	},
	"init": {
		run:      (*app).initCmd,
		args:     "[-locked] [cloud...]",
		synopsis: "write " + config.ProjectFile + " and pin the packs in " + config.LockFile,
	},
	"update": {
		run:      (*app).update,
		args:     "[address...]",
		synopsis: "move the packs' pins to the newest allowed versions",
	},
	cmdPlugin: {
		run:      (*app).plugin,
		args:     "<list|search|path|mirror|prune|dev> ...",
		synopsis: "manage the plugins (packs) localcloud runs",
	},
	cmdVersion: {run: (*app).version, synopsis: "print the version"},
}

// order is the order the usage lists commands in.
var order = []string{
	"start", "stop", "status", "logs", "reset", "env", cmdServices, cmdEnable, cmdDisable,
	"console", "init", "update", cmdPlugin, cmdVersion,
}

func (a *app) usage() string {
	var b strings.Builder
	if a.cloud != "" {
		fmt.Fprintf(
			&b,
			"%s: the %s cloud on your machine (localcloud with the %s pack)\n\nusage:\n",
			a.name,
			a.cloud,
			a.cloud,
		)
	} else {
		fmt.Fprintf(&b, "localcloud: clouds on your machine, served as cloud packs\n\nusage:\n")
	}
	for _, name := range order {
		c := commands[name]
		line := a.name + " " + name
		if c.cloud && a.cloud == "" {
			line += " <cloud>"
		}
		if c.args != "" {
			line += " " + c.args
		}
		fmt.Fprintf(&b, "  %-52s %s\n", line, c.synopsis)
	}
	b.WriteString(`
start flags:
  -runtime kind|docker   where the cloud runs (default kind: a one-node kind cluster localcloud makes)
  -cluster NAME          the kind cluster (default localcloud)
  -services a,b          the services to run (default: the configuration's, else the pack's defaults)
  -port N                the port on this machine clients use (default: the cloud's well-known port)
  -set key=value         a pack option, repeatable
  -engines               run the pack's real engines (its engines option; on docker that mounts the
                         Docker socket into the pack's workload: root-equivalent on the Docker host)
  -engines-host-ports A-B, -engines-node-ports C-D
                         the engines' port pool on kind, mapped when localcloud makes the cluster
                         (default: the cloud's, such as 4510-4559 to 30510-30559; none maps none)

configuration:
  ` + config.ProjectFile + ` (the project's, found from here up), $XDG_CONFIG_HOME/localcloud/config.yaml (yours),
  and LOCALCLOUD_RUNTIME, LOCALCLOUD_CLUSTER, LOCALCLOUD_SERVICES, LOCALCLOUD_PORT, LOCALCLOUD_ENGINES,
  LOCALCLOUD_ENGINES_HOST_PORTS, LOCALCLOUD_ENGINES_NODE_PORTS; flags win. Its addons: list is installed
  after the pack, each the plugin its plugins: map pins.
`)
	if a.cloud != "" {
		if lg, ok := legacies[a.cloud]; ok {
			fmt.Fprintf(&b, "  %s also reads %s, %s and %s* variables when localcloud's are absent.\n",
				a.name, lg.project, filepath.Join("$XDG_CONFIG_HOME", lg.user), lg.prefix)
		}
	}
	fmt.Fprintf(&b, "\nrun \"%s <command> -h\" for a command's flags\n", a.name)
	return b.String()
}

func (a *app) run(args []string) int {
	if len(args) == 0 {
		say(a.stderr, "%s", a.usage())
		return 2
	}
	switch args[0] {
	case "-v", "--version":
		args[0] = cmdVersion
	case "help", "-h", "--help":
		say(a.stdout, "%s", a.usage())
		return 0
	}
	c, ok := commands[args[0]]
	if !ok {
		say(a.stderr, "%s: unknown command %q\n\n%s", a.name, args[0], a.usage())
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := c.run(a, ctx, args[1:])
	var ue *usageError
	switch {
	case err == nil:
		return 0
	case errors.Is(err, flag.ErrHelp):
		return 0
	case errors.As(err, &ue):
		say(a.stderr, "%s %s: %s", a.name, args[0], ue.msg)
		return 2
	case errors.Is(err, errQuiet):
		return 1
	default:
		say(a.stderr, "%s: %v", a.name, err)
		return 1
	}
}

// errQuiet fails a command that has already said why.
var errQuiet = errors.New("failed")

// parse parses fs's flags wherever they are among args, so
// `localcloud start aws -runtime docker` works as well as
// `localcloud start -runtime docker aws`, and returns the other arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var rest []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, err
			}
			return nil, usagef("%v", err)
		}
		args = fs.Args()
		if len(args) == 0 {
			return rest, nil
		}
		if args[0] == "--" {
			return append(rest, args[1:]...), nil
		}
		rest = append(rest, args[0])
		args = args[1:]
	}
}

func (a *app) flags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(a.name+" "+name, flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	return fs
}

func openBrowser(ctx context.Context, url string) error {
	opener := "xdg-open"
	if goruntime.GOOS == "darwin" {
		opener = "open"
	}
	return exec.CommandContext(ctx, opener, url).Run() //nolint:gosec // the cloud's own endpoint
}
