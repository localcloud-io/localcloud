// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/localcloud-io/localcloud/internal/config"
)

// The clouds localcloud knows by name: the command aliases (argv[0]) and
// the ports localcloud publishes for them. This is the only place the core
// names a cloud; everything else about a cloud is its pack's.

// aliases maps a command name to the cloud it runs: `localaws start` is
// `localcloud start aws`.
var aliases = map[string]string{"localaws": aws}

// aws is the AWS cloud's name.
const aws = "aws"

// wellKnown are the clouds whose pack listens on a well-known port: the
// host port clients use, and the node port localcloud maps it to on kind.
// A pack takes them as its "port" and "node-port" options. engineHost and
// engineNode are the default pool a pack's engines are reached through
// from this machine on kind (the AWS gateway's -engines-host-ports and
// -engines-node-ports defaults).
var wellKnown = map[string]struct {
	engineHost, engineNode string
	port, nodePort         int
}{
	aws: {port: 4566, nodePort: 30566, engineHost: "4510-4559", engineNode: "30510-30559"},
}

// legacy is the configuration localaws read before it became localcloud's
// alias: its project file, user file and variables, read as fallbacks
// when the alias runs.
type legacy struct {
	project string // .localaws.yaml
	user    string // localaws/config.yaml in the user configuration directory
	prefix  string // LOCALAWS_
}

var legacies = map[string]legacy{
	aws: {project: ".localaws.yaml", user: filepath.Join("localaws", "config.yaml"), prefix: "LOCALAWS_"},
}

// legacyProject is what a .localaws.yaml may say.
type legacyProject struct {
	Services []string `json:"services"`
}

// legacyUser is what localaws's user configuration may say.
type legacyUser struct {
	Listen    string   `json:"listen"`
	Runtime   string   `json:"runtime"`
	LogFormat string   `json:"logFormat"`
	Image     string   `json:"image"`
	Cluster   string   `json:"cluster"`
	Services  []string `json:"services"`
}

// applyLegacy fills in the files localcloud did not find from cloud's
// legacy ones, with a notice for each it read.
func applyLegacy(l *config.Loaded, cloud, dir string, env config.Env) error {
	lg, ok := legacies[cloud]
	if !ok {
		return nil
	}
	if l.Project == nil {
		if err := legacyProjectFile(l, lg, cloud, dir); err != nil {
			return err
		}
	}
	if l.User == nil {
		return legacyUserFile(l, lg, cloud, env)
	}
	return nil
}

func legacyProjectFile(l *config.Loaded, lg legacy, cloud, dir string) error {
	path, err := config.Find(dir, lg.project)
	if err != nil || path == "" {
		return err
	}
	var p legacyProject
	if err := readStrict(path, &p); err != nil {
		return err
	}
	if len(p.Services) == 0 {
		return fmt.Errorf("%s lists no services; list some, or delete it to run the defaults", path)
	}
	l.Project = &config.File{Clouds: map[string]config.Cloud{cloud: {Services: p.Services}}}
	l.Notices = append(l.Notices, fmt.Sprintf("read %s; %s is its replacement", path, config.ProjectFile))
	return nil
}

func legacyUserFile(l *config.Loaded, lg legacy, cloud string, env config.Env) error {
	home, err := config.XDGConfigHome(env)
	if err != nil {
		return err
	}
	path := filepath.Join(home, lg.user)
	var u legacyUser
	if rerr := readStrict(path, &u); errors.Is(rerr, fs.ErrNotExist) {
		return nil
	} else if rerr != nil {
		return rerr
	}
	f, err := u.file(cloud)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	l.User = f
	l.Notices = append(l.Notices, fmt.Sprintf("read %s; %s is its replacement", path, l.UserPath))
	return nil
}

func (u legacyUser) file(cloud string) (*config.File, error) {
	c := config.Cloud{Services: u.Services, Options: map[string]string{}}
	if u.Image != "" {
		c.Options["image"] = u.Image
	}
	if u.Listen != "" {
		p, err := listenPort(u.Listen)
		if err != nil {
			return nil, fmt.Errorf("listen: %w", err)
		}
		c.Port = p
	}
	f := &config.File{Cluster: u.Cluster, Clouds: map[string]config.Cloud{cloud: c}}
	switch u.Runtime {
	case "", config.RuntimeKind, config.RuntimeDocker:
		f.Runtime = u.Runtime
	case "process":
		return nil, errors.New("runtime: process is gone; use docker (localaws start -runtime docker)")
	default:
		return nil, fmt.Errorf("runtime: %q is not kind or docker", u.Runtime)
	}
	if err := f.Validate(); err != nil {
		return nil, err
	}
	return f, nil
}

// applyLegacyEnv applies cloud's legacy variables: the prefix's RUNTIME,
// CLUSTER and SERVICES, and for the AWS gateway's own settings, LISTEN
// (the port), IMAGE and ENDPOINT (pack options).
func applyLegacyEnv(s *config.Settings, cloud string, env config.Env) error {
	lg, ok := legacies[cloud]
	if !ok {
		return nil
	}
	if v := env(lg.prefix + "RUNTIME"); v == "process" {
		return fmt.Errorf("%sRUNTIME=process is gone; use docker", lg.prefix)
	}
	if err := s.ApplyEnv(env, lg.prefix); err != nil {
		return err
	}
	if v := env(lg.prefix + "LISTEN"); v != "" {
		p, err := listenPort(v)
		if err != nil {
			return fmt.Errorf("%sLISTEN: %w", lg.prefix, err)
		}
		s.Port = p
	}
	if v := env(lg.prefix + "IMAGE"); v != "" {
		s.Options["image"] = v
	}
	if v := env(lg.prefix + "ENDPOINT"); v != "" {
		s.Options["endpoint"] = strings.TrimSuffix(v, "/")
	}
	return nil
}

// listenPort is the port of a listen address: ":4566", "127.0.0.1:4566".
func listenPort(addr string) (int, error) {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, err
	}
	return config.ParsePort(port)
}

func readStrict(path string, v any) error {
	data, err := os.ReadFile(path) //nolint:gosec // a configuration path, found, not taken from input
	if err != nil {
		return err
	}
	if err := yaml.UnmarshalStrict(data, v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}
