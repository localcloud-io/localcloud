// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func envOf(m map[string]string) Env { return func(k string) string { return m[k] } }

func TestLoadMergesProjectOverUser(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	env := map[string]string{"HOME": home}
	write(t, filepath.Join(home, ".config", Dir, "config.yaml"),
		"runtime: docker\ncluster: u\nclouds:\n  aws:\n    services: [s3]\n    port: 5000\n    options: {a: user, b: user}\n")
	write(t, filepath.Join(root, ProjectFile), "cluster: p\nclouds:\n  aws:\n    options: {b: project}\n  gcp: {}\n")
	sub := filepath.Join(root, "x", "y")
	if err := os.MkdirAll(sub, 0o750); err != nil {
		t.Fatal(err)
	}
	l, err := Load(sub, envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	if l.ProjectPath != filepath.Join(root, ProjectFile) || l.LockPath() != filepath.Join(root, LockFile) {
		t.Errorf("paths %q %q", l.ProjectPath, l.LockPath())
	}
	if !slices.Equal(l.Clouds(), []string{"aws", "gcp"}) {
		t.Errorf("clouds %v", l.Clouds())
	}
	s := l.Settings("aws")
	if s.Runtime != "docker" || s.Cluster != "p" || s.Port != 5000 || !slices.Equal(s.Services, []string{"s3"}) ||
		s.Options["a"] != "user" || s.Options["b"] != "project" {
		t.Errorf("settings %+v", s)
	}
	env["LOCALCLOUD_SERVICES"] = "sqs, sns,"
	env["LOCALCLOUD_PORT"] = "6000"
	if err := s.ApplyEnv(envOf(env), EnvPrefix); err != nil {
		t.Fatal(err)
	}
	if s.Port != 6000 || !slices.Equal(s.Services, []string{"sqs", "sns"}) {
		t.Errorf("after env %+v", s)
	}
	env["LOCALCLOUD_PORT"] = "70000"
	if err := s.ApplyEnv(envOf(env), EnvPrefix); err == nil {
		t.Error("a port of 70000 was taken")
	}
}

func TestNoFilesIsDefaults(t *testing.T) {
	home := t.TempDir()
	l, err := Load(t.TempDir(), envOf(map[string]string{"HOME": home, "XDG_CONFIG_HOME": filepath.Join(home, "cfg")}))
	if err != nil {
		t.Fatal(err)
	}
	if l.LockPath() != filepath.Join(home, "cfg", Dir, LockFile) {
		t.Errorf("lock %q", l.LockPath())
	}
	s := l.Settings("aws")
	s.Defaults()
	if s.Runtime != RuntimeKind || s.Cluster != DefaultCluster || s.Pack != DefaultPack {
		t.Errorf("defaults %+v", s)
	}
}

func TestBadFilesAreRefused(t *testing.T) {
	for content, want := range map[string]string{
		"clouds:\n  aws:\n    servics: [s3]\n": "unknown field",
		"runtime: process\n":                   "not one of kind, docker",
		"clouds:\n  aws:\n    port: 99999\n":   "is not a port",
	} {
		root := t.TempDir()
		write(t, filepath.Join(root, ProjectFile), content)
		_, err := Load(root, envOf(map[string]string{"HOME": t.TempDir()}))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", content, err, want)
		}
	}
}
