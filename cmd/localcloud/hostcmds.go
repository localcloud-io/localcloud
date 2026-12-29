// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/blairham/plugin-registry/host"
	"github.com/blairham/plugin-registry/hostcmd"
	"github.com/hashicorp/cli"
	"sigs.k8s.io/yaml"

	"github.com/localcloud-io/localcloud/internal/config"
	"github.com/localcloud-io/localcloud/internal/packs"
	"github.com/localcloud-io/localcloud/pack"
)

// hostCommand runs one of the plugin registry's shared commands
// (github.com/blairham/plugin-registry/hostcmd) on localcloud's host.
func (a *app) hostCommand(key string, args []string, clouds func(*config.Loaded) []string) error {
	cmds := hostcmd.Commands(hostcmd.Options{
		UI:    &cli.BasicUi{Writer: a.stdout, ErrorWriter: a.stderr},
		Out:   a.stdout,
		Name:  a.name,
		Group: cmdPlugin,
		Host: func() (*host.Host, error) {
			l, err := config.Load(a.dir, a.env)
			if err != nil {
				return nil, err
			}
			if a.cloud != "" {
				if err := applyLegacy(l, a.cloud, a.dir, a.env); err != nil {
					return nil, err
				}
			}
			req := map[string]string{}
			for _, c := range clouds(l) {
				s := l.Settings(c)
				s.Defaults()
				req[c] = s.Pack
			}
			// The add-ons' plugins too, so init pins them and update moves them.
			return packs.Host(packs.Config{
				Stderr: a.stderr, Requires: req, Addons: l.Plugins(), Version: Version, LockPath: l.LockPath(),
			})
		},
	})
	f, ok := cmds[key]
	if !ok {
		return fmt.Errorf("the registry has no %q command", key)
	}
	c, err := f()
	if err != nil {
		return err
	}
	if slices.Contains(args, "-h") || slices.Contains(args, "--help") {
		say(a.stdout, "%s", c.Help())
		return nil
	}
	if code := c.Run(args); code != 0 {
		return errQuiet
	}
	return nil
}

// configured are the clouds the configuration names, and an alias's own.
func (a *app) configured(l *config.Loaded) []string {
	clouds := l.Clouds()
	if a.cloud != "" && !slices.Contains(clouds, a.cloud) {
		clouds = append(clouds, a.cloud)
	}
	return clouds
}

// initCmd writes localcloud.yaml naming the clouds, when the project has
// none, then pins each cloud's pack in localcloud.lock.
func (a *app) initCmd(_ context.Context, args []string) error {
	var clouds, pass []string
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			pass = append(pass, arg)
		} else {
			clouds = append(clouds, arg)
		}
	}
	if a.cloud != "" && len(clouds) == 0 {
		clouds = []string{a.cloud}
	}
	for _, c := range clouds {
		if err := pack.ValidCloud(c); err != nil {
			return usagef("%v", err)
		}
	}
	if err := a.ensureProject(clouds); err != nil {
		return err
	}
	return a.hostCommand("init", pass, a.configured)
}

// ensureProject writes localcloud.yaml naming clouds when the project has
// none, and refuses a cloud an existing one does not name.
func (a *app) ensureProject(clouds []string) error {
	l, err := config.Load(a.dir, a.env)
	if err != nil {
		return err
	}
	switch {
	case l.Project == nil && len(clouds) == 0:
		return usagef("name the clouds the project uses, such as `%s init aws`", a.name)
	case l.Project == nil:
		if err := writeProject(filepath.Join(a.dir, config.ProjectFile), clouds); err != nil {
			return err
		}
		say(a.stdout, "wrote %s", config.ProjectFile)
		return nil
	}
	var missing []string
	for _, c := range clouds {
		if _, ok := l.Project.Clouds[c]; !ok {
			missing = append(missing, c)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s does not name %s; add it under clouds", l.ProjectPath, strings.Join(missing, ", "))
	}
	return nil
}

func writeProject(path string, clouds []string) error {
	f := config.File{Clouds: map[string]config.Cloud{}}
	for _, c := range clouds {
		f.Clouds[c] = config.Cloud{}
	}
	data, err := yaml.Marshal(f)
	if err != nil {
		return err
	}
	head := "# localcloud's project file: the clouds this project runs, and how.\n" +
		"# Each cloud takes services, port, options (its pack's) and pack (a version constraint).\n"
	// O_EXCL: never overwrite a project file. The path is the working
	// directory's localcloud.yaml, not input; the file is read by everyone.
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // see above
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s exists", path)
	}
	if err != nil {
		return err
	}
	if _, err := out.Write(append([]byte(head), data...)); err != nil {
		_ = out.Close() //nolint:errcheck // the write's error is the one to report
		return err
	}
	return out.Close()
}

func (a *app) update(_ context.Context, args []string) error {
	return a.hostCommand("update", args, a.configured)
}

// pluginKeys maps `plugin <sub>` to the registry command it runs.
var pluginKeys = map[string]string{
	"list": "plugin list", "search": "plugin search", "path": "plugin path", "mirror": "plugin mirror",
	"prune": "cache prune",
}

func (a *app) plugin(_ context.Context, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		return usagef("usage: %s plugin list | search <text> | path <address> | mirror <dir> | prune | "+
			"dev link|unlink|list|trust ...", a.name)
	}
	key, rest := pluginKeys[args[0]], args[1:]
	if args[0] == "dev" {
		if len(rest) == 0 {
			return usagef("usage: %s plugin dev link|unlink|list|trust ...", a.name)
		}
		key, rest = "dev "+rest[0], rest[1:]
	}
	if key == "" {
		return usagef("no plugin command %q", args[0])
	}
	return a.hostCommand(key, rest, a.configured)
}
