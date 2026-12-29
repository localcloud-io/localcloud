// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package config is localcloud's configuration: the project file
// (localcloud.yaml, found from the working directory up), the user file
// ($XDG_CONFIG_HOME/localcloud/config.yaml) and LOCALCLOUD_* variables,
// merged into the settings one command runs with. Flags win over all of
// them, then variables, then the project file, then the user file.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"sigs.k8s.io/yaml"
)

const (
	// ProjectFile is the project's configuration file.
	ProjectFile = "localcloud.yaml"
	// LockFile is the plugin lock, beside the project file (or in the user
	// configuration directory when there is no project).
	LockFile = "localcloud.lock"
	// Dir is localcloud's directory under the XDG base directories.
	Dir = "localcloud"

	// RuntimeKind runs a cloud in a kind cluster localcloud makes: the default.
	RuntimeKind = "kind"
	// RuntimeDocker runs a cloud on this machine's Docker daemon, with no cluster.
	RuntimeDocker = "docker"
	// DefaultCluster is the kind cluster's name when nothing names one.
	DefaultCluster = "localcloud"
)

// Runtimes are the runtimes start takes.
var Runtimes = []string{RuntimeKind, RuntimeDocker}

// File is what a project or user configuration file may say.
type File struct {
	// Clouds configures each cloud by name.
	Clouds map[string]Cloud `json:"clouds,omitempty"`
	// Runtime is where clouds run: kind (the default) or docker.
	Runtime string `json:"runtime,omitempty"`
	// Cluster is the kind cluster's name (default localcloud).
	Cluster string `json:"cluster,omitempty"`
	// Plugins pins the add-ons' plugins: an address such as
	// localcloud-io/cluster/addon/eks to a version constraint.
	Plugins map[string]string `json:"plugins,omitempty"`
	// Addons are installed on the cluster, in order, after the packs.
	Addons []Addon `json:"addons,omitempty"`
}

// Cloud is one cloud's settings.
type Cloud struct {
	// Options are the pack's own install options.
	Options map[string]string `json:"options,omitempty"`
	// Pack is the version constraint on the cloud's pack, such as
	// ">= 0.0.0, < 0.1.0" (the default).
	Pack string `json:"pack,omitempty"`
	// Services are the services to run; none means the pack's defaults.
	Services []string `json:"services,omitempty"`
	// Engines turns on the pack's real engines (its engines option);
	// nil leaves it to a lower file.
	Engines *bool `json:"engines,omitempty"`
	// EnginesHostPorts and EnginesNodePorts are the engines' port pool on
	// kind, such as 4510-4559 and 30510-30559: host port i of the first is
	// node port i of the second. A cluster gets the pool when localcloud
	// makes it. "none" maps none; empty means the cloud's default.
	EnginesHostPorts string `json:"enginesHostPorts,omitempty"`
	EnginesNodePorts string `json:"enginesNodePorts,omitempty"`
	// Port is the port on this machine clients reach the cloud at; zero
	// means the cloud's default.
	Port int `json:"port,omitempty"`
}

// Loaded is the configuration found for one directory.
type Loaded struct {
	// Project is the project file's contents; nil when there is none.
	Project *File
	// User is the user file's contents; nil when there is none.
	User *File
	// ProjectPath is the project file's path; empty when there is none.
	ProjectPath string
	// UserPath is where the user file is (or would be).
	UserPath string
	// Notices are one-line messages for the user, such as a fallback read.
	Notices []string
}

// Env reads an environment variable; tests pass their own.
type Env func(string) string

// XDGConfigHome is $XDG_CONFIG_HOME, or ~/.config.
func XDGConfigHome(env Env) (string, error) {
	return xdg(env, "XDG_CONFIG_HOME", ".config")
}

// XDGStateHome is $XDG_STATE_HOME, or ~/.local/state.
func XDGStateHome(env Env) (string, error) {
	return xdg(env, "XDG_STATE_HOME", filepath.Join(".local", "state"))
}

func xdg(env Env, name, def string) (string, error) {
	if v := env(name); v != "" {
		return v, nil
	}
	home := env("HOME")
	if home == "" {
		var err error
		if home, err = os.UserHomeDir(); err != nil {
			return "", err
		}
	}
	return filepath.Join(home, def), nil
}

// Load reads the project file at or above dir and the user file.
func Load(dir string, env Env) (*Loaded, error) {
	l := &Loaded{}
	cfgHome, err := XDGConfigHome(env)
	if err != nil {
		return nil, err
	}
	l.UserPath = filepath.Join(cfgHome, Dir, "config.yaml")
	if l.User, err = readOptional(l.UserPath); err != nil {
		return nil, err
	}
	if l.ProjectPath, err = Find(dir, ProjectFile); err != nil {
		return nil, err
	}
	if l.ProjectPath != "" {
		if l.Project, err = readOptional(l.ProjectPath); err != nil {
			return nil, err
		}
	}
	return l, nil
}

// readOptional is read, with no file being nil rather than an error.
func readOptional(path string) (*File, error) {
	f, err := read(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil //nolint:nilnil // no file is no settings
	}
	return f, err
}

// Find returns the nearest file called name at or above dir; empty when
// there is none.
func Find(dir, name string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		p := filepath.Join(dir, name)
		if _, err := os.Stat(p); err == nil {
			return p, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}

// read parses a configuration file strictly, so a typo in a key is an
// error, not a silently ignored setting.
func read(path string) (*File, error) {
	data, err := os.ReadFile(path) //nolint:gosec // a configuration path, found, not taken from input
	if err != nil {
		return nil, err
	}
	var f File
	if err := yaml.UnmarshalStrict(data, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := f.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &f, nil
}

// Validate reports settings no command could use.
func (f *File) Validate() error {
	var errs []error
	if f.Runtime != "" && !slices.Contains(Runtimes, f.Runtime) {
		errs = append(errs, fmt.Errorf("runtime: %q is not one of %s", f.Runtime, strings.Join(Runtimes, ", ")))
	}
	for _, name := range slices.Sorted(maps.Keys(f.Clouds)) {
		c := f.Clouds[name]
		if c.Port < 0 || c.Port > 65535 {
			errs = append(errs, fmt.Errorf("clouds.%s.port: %d is not a port", name, c.Port))
		}
		if err := validPoolValue(c.EnginesHostPorts); err != nil {
			errs = append(errs, fmt.Errorf("clouds.%s.enginesHostPorts: %w", name, err))
		}
		if err := validPoolValue(c.EnginesNodePorts); err != nil {
			errs = append(errs, fmt.Errorf("clouds.%s.enginesNodePorts: %w", name, err))
		}
	}
	errs = append(errs, validateAddons(f.Addons, f.Plugins)...)
	return errors.Join(errs...)
}

// LockPath is the plugin lock's path: beside the project file, or in the
// user configuration directory.
func (l *Loaded) LockPath() string {
	if l.ProjectPath != "" {
		return filepath.Join(filepath.Dir(l.ProjectPath), LockFile)
	}
	return filepath.Join(filepath.Dir(l.UserPath), LockFile)
}

// Clouds are the clouds the files configure, sorted.
func (l *Loaded) Clouds() []string {
	set := map[string]bool{}
	for _, f := range []*File{l.Project, l.User} {
		if f != nil {
			for c := range f.Clouds {
				set[c] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(set))
}

// Settings are what one command runs one cloud with.
type Settings struct {
	Options map[string]string
	Runtime string
	Cluster string
	Pack    string
	Cloud   string
	// EnginesHostPorts and EnginesNodePorts are the engines' port pool;
	// empty means the cloud's default, NoPool none.
	EnginesHostPorts string
	EnginesNodePorts string
	Services         []string
	Port             int
	// Engines is the pack's engines option.
	Engines bool
}

// DefaultPack is a pack's version constraint when nothing sets one.
const DefaultPack = ">= 0.0.0, < 0.1.0"

// Settings merges the files for cloud. The variables (ApplyEnv) and flags
// are the caller's to apply on top.
func (l *Loaded) Settings(cloud string) Settings {
	s := Settings{Cloud: cloud, Options: map[string]string{}}
	// User first, then the project over it.
	for _, f := range []*File{l.User, l.Project} {
		if f == nil {
			continue
		}
		s.Runtime = or(f.Runtime, s.Runtime)
		s.Cluster = or(f.Cluster, s.Cluster)
		c, ok := f.Clouds[cloud]
		if !ok {
			continue
		}
		if len(c.Services) > 0 {
			s.Services = c.Services
		}
		if c.Port != 0 {
			s.Port = c.Port
		}
		s.Pack = or(c.Pack, s.Pack)
		if c.Engines != nil {
			s.Engines = *c.Engines
		}
		s.EnginesHostPorts = or(c.EnginesHostPorts, s.EnginesHostPorts)
		s.EnginesNodePorts = or(c.EnginesNodePorts, s.EnginesNodePorts)
		maps.Copy(s.Options, c.Options)
	}
	return s
}

// EnvPrefix is the prefix of localcloud's own variables.
const EnvPrefix = "LOCALCLOUD_"

// ApplyEnv applies <prefix>RUNTIME, CLUSTER, SERVICES, PORT, ENGINES,
// ENGINES_HOST_PORTS and ENGINES_NODE_PORTS.
func (s *Settings) ApplyEnv(env Env, prefix string) error {
	s.Runtime = or(env(prefix+"RUNTIME"), s.Runtime)
	s.Cluster = or(env(prefix+"CLUSTER"), s.Cluster)
	s.EnginesHostPorts = or(env(prefix+"ENGINES_HOST_PORTS"), s.EnginesHostPorts)
	s.EnginesNodePorts = or(env(prefix+"ENGINES_NODE_PORTS"), s.EnginesNodePorts)
	if v := env(prefix + "ENGINES"); v != "" {
		b, err := parseBool(v)
		if err != nil {
			return fmt.Errorf("%sENGINES: %w", prefix, err)
		}
		s.Engines = b
	}
	if v := env(prefix + "SERVICES"); v != "" {
		s.Services = SplitList(v)
	}
	if v := env(prefix + "PORT"); v != "" {
		p, err := ParsePort(v)
		if err != nil {
			return fmt.Errorf("%sPORT: %w", prefix, err)
		}
		s.Port = p
	}
	return nil
}

// Defaults fills in what nothing set.
func (s *Settings) Defaults() {
	s.Runtime = or(s.Runtime, RuntimeKind)
	s.Cluster = or(s.Cluster, DefaultCluster)
	s.Pack = or(s.Pack, DefaultPack)
}

// Validate reports settings start cannot use.
func (s *Settings) Validate() error {
	if !slices.Contains(Runtimes, s.Runtime) {
		return fmt.Errorf("runtime %q is not one of %s", s.Runtime, strings.Join(Runtimes, ", "))
	}
	if s.Port < 0 || s.Port > 65535 {
		return fmt.Errorf("port %d is not a port", s.Port)
	}
	if err := validPoolValue(s.EnginesHostPorts); err != nil {
		return fmt.Errorf("engine host ports: %w", err)
	}
	if err := validPoolValue(s.EnginesNodePorts); err != nil {
		return fmt.Errorf("engine node ports: %w", err)
	}
	return nil
}

// SplitList splits a comma-separated list, dropping empty items.
func SplitList(v string) []string {
	var out []string
	for item := range strings.SplitSeq(v, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// ParsePort parses a port number, 1 to 65535.
func ParsePort(v string) (int, error) {
	p, err := strconv.Atoi(v)
	if err != nil || p < 1 || p > 65535 {
		return 0, fmt.Errorf("%q is not a port (1 to 65535)", v)
	}
	return p, nil
}

func or(s, def string) string {
	if s != "" {
		return s
	}
	return def
}
