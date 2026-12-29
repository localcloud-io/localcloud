// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParsePool(t *testing.T) {
	p, err := ParsePool("4510-4559", " 30510 - 30559 ")
	if err != nil || p.Host != (PortRange{4510, 4559}) || p.Node != (PortRange{30510, 30559}) ||
		p.String() != "4510-4559:30510-30559" || p.Host.Size() != 50 {
		t.Errorf("pool %+v, %v", p, err)
	}
	if p, err := ParsePool(NoPool, NoPool); p != nil || err != nil {
		t.Errorf("none: %+v, %v", p, err)
	}
	for _, c := range [][3]string{
		{"4510-4559", "30510-30519", "one for one"},
		{"4510", "30510", "not a port range"},
		{"0-9", "30000-30009", "not a port"},
		{"9-1", "30000-30008", "runs backwards"},
		{"4510-4559", "29000-29049", "outside the node port range"},
		{"4510-4559", "32750-32799", "outside the node port range"},
		{"1-1001", "30000-31000", "at most 1000"},
		{NoPool, "30510-30559", "set both to none"},
	} {
		if _, err := ParsePool(c[0], c[1]); err == nil || !strings.Contains(err.Error(), c[2]) {
			t.Errorf("%s %s: %v, want %q", c[0], c[1], err, c[2])
		}
	}
}

func TestEnginesSettings(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	env := map[string]string{"HOME": home}
	write(t, filepath.Join(home, ".config", Dir, "config.yaml"),
		"clouds:\n  aws:\n    engines: true\n    enginesHostPorts: 5000-5009\n    enginesNodePorts: 31000-31009\n")
	write(t, filepath.Join(root, ProjectFile), "clouds:\n  aws:\n    engines: false\n    enginesHostPorts: 6000-6009\n")
	l, err := Load(root, envOf(env))
	if err != nil {
		t.Fatal(err)
	}
	s := l.Settings("aws")
	if s.Engines || s.EnginesHostPorts != "6000-6009" || s.EnginesNodePorts != "31000-31009" {
		t.Errorf("files: %+v", s)
	}
	env["LOCALCLOUD_ENGINES"] = "1"
	env["LOCALCLOUD_ENGINES_HOST_PORTS"] = "7000-7009"
	if err := s.ApplyEnv(envOf(env), EnvPrefix); err != nil {
		t.Fatal(err)
	}
	if !s.Engines || s.EnginesHostPorts != "7000-7009" || s.EnginesNodePorts != "31000-31009" {
		t.Errorf("env: %+v", s)
	}
	env["LOCALCLOUD_ENGINES"] = "sometimes"
	if err := s.ApplyEnv(envOf(env), EnvPrefix); err == nil {
		t.Error("LOCALCLOUD_ENGINES=sometimes was taken")
	}
	s.Defaults()
	s.EnginesNodePorts = "lots"
	if err := s.Validate(); err == nil || !strings.Contains(err.Error(), "engine node ports") {
		t.Errorf("validate: %v", err)
	}
}

func TestAddonsMerge(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	write(t, filepath.Join(home, ".config", Dir, "config.yaml"), `addons:
  - name: a
    options: {x: user}
  - name: b
  - name: c
plugins:
  cluster/addon/a: "*"
  localcloud-io/cluster/addon/b: ">= 0.1"
`)
	write(t, filepath.Join(root, ProjectFile), `addons:
  - name: a
    options: {x: project}
  - name: b
    enabled: false
  - name: d
plugins:
  localcloud-io/cluster/addon/a: ">= 0.2"
`)
	l, err := Load(root, envOf(map[string]string{"HOME": home}))
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, 3)
	for _, a := range l.Addons() {
		got = append(got, a.Name+string(a.Options))
	}
	if !slices.Equal(got, []string{`a{"x":"project"}`, "c", "d"}) {
		t.Errorf("addons %v", got)
	}
	p := l.Plugins()
	if p["a"] != ">= 0.2" || p["b"] != ">= 0.1" || len(p) != 2 {
		t.Errorf("plugins %v", p)
	}
	if err := CheckAddons(l.Addons(), p); err == nil || !strings.Contains(err.Error(), `"c"`) ||
		!strings.Contains(err.Error(), "localcloud-io/cluster/addon/d") {
		t.Errorf("check: %v", err)
	}
}

func TestBadAddonsAreRefused(t *testing.T) {
	for content, want := range map[string]string{
		"addons:\n  - options: {a: 1}\n":                 "needs a name",
		"addons:\n  - name: -x\n":                        "not a valid add-on name",
		"addons:\n  - name: x\n  - name: x\n":            "listed twice",
		"addons:\n  - name: x\n    options: [1]\n":       "a mapping",
		"addons:\n  - name: x\n    nope: 1\n":            "unknown field",
		"plugins:\n  cluster/provider/kind: \"*\"\n":     "not an add-on plugin's address",
		"plugins:\n  cluster/addon/x: \"\"\n":            "a version constraint",
		"clouds:\n  aws:\n    enginesHostPorts: 4510-\n": "enginesHostPorts",
		"clouds:\n  aws:\n    engines: maybe\n":          "engines",
	} {
		root := t.TempDir()
		write(t, filepath.Join(root, ProjectFile), content)
		_, err := Load(root, envOf(map[string]string{"HOME": t.TempDir()}))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", content, err, want)
		}
	}
}
