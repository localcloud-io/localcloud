// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/blairham/cluster-providers/kind"

	"github.com/localcloud-io/localcloud/internal/config"
)

// poolOf returns the ports after the cloud's own port: the engines' pool.
func poolOf(t *testing.T, ports []kind.Port) (first, last kind.Port, n int) {
	t.Helper()
	if len(ports) < 2 {
		return kind.Port{}, kind.Port{}, 0
	}
	return ports[1], ports[len(ports)-1], len(ports) - 1
}

// On kind, localaws maps aws's default pool at creation and tells the pack
// nothing about it (the gateway's default is that pool); --engines passes
// the engines option.
func TestEnginesPoolDefault(t *testing.T) {
	h := newHarness(t, "localaws")
	h.ok("start", "-engines")
	first, last, n := poolOf(t, h.sessions.opened[0].Ports)
	if n != 50 || first.HostPort != 4510 || first.ContainerPort != 30510 || last.HostPort != 4559 ||
		last.ContainerPort != 30559 {
		t.Errorf("pool %d ports %+v..%+v", n, first, last)
	}
	r := h.pack.requests[0]
	if r.Options["engines"] != "true" {
		t.Errorf("options %v: no engines=true", r.Options)
	}
	if _, ok := r.Options["engines-host-ports"]; ok {
		t.Errorf("options %v: the default pool was passed", r.Options)
	}
	if got := h.state().Clouds["aws"].EnginePool; got != "4510-4559:30510-30559" {
		t.Errorf("recorded pool %q", got)
	}
	out := h.ok("status")
	if !strings.Contains(out, "engine ports: host 4510-4559 -> node 30510-30559") {
		t.Errorf("status: %q", out)
	}
	var js struct{ EnginePool string }
	if err := json.Unmarshal([]byte(h.ok("status", "-json")), &js); err != nil || js.EnginePool == "" {
		t.Errorf("status -json: %+v %v", js, err)
	}
}

// Without engines the pool is still mapped (kind cannot add it later), and
// no engines option is passed.
func TestEnginesOffStillMapsThePool(t *testing.T) {
	h := newHarness(t, "localaws")
	h.ok("start")
	if _, _, n := poolOf(t, h.sessions.opened[0].Ports); n != 50 {
		t.Errorf("pool of %d ports", n)
	}
	if _, ok := h.pack.requests[0].Options["engines"]; ok {
		t.Errorf("options %v", h.pack.requests[0].Options)
	}
}

// Flags over variables over the project file over the user file, for the
// engines option and each end of the pool.
func TestEnginesPrecedence(t *testing.T) {
	h := newHarness(t, "localcloud")
	h.write(filepath.Join(h.env["XDG_CONFIG_HOME"], config.Dir, "config.yaml"),
		"clouds:\n  aws:\n    engines: true\n    enginesHostPorts: 5000-5009\n    enginesNodePorts: 31000-31009\n")
	h.write(filepath.Join(h.dir, config.ProjectFile),
		"clouds:\n  aws:\n    engines: false\n    enginesHostPorts: 6000-6009\n")
	h.env["LOCALCLOUD_ENGINES"] = "true"
	h.env["LOCALCLOUD_ENGINES_NODE_PORTS"] = "32000-32009"
	h.ok("start", "aws", "-engines-host-ports", "7000-7009")
	first, last, n := poolOf(t, h.sessions.opened[0].Ports)
	if n != 10 || first.HostPort != 7000 || first.ContainerPort != 32000 || last.HostPort != 7009 ||
		last.ContainerPort != 32009 {
		t.Errorf("pool %d ports %+v..%+v", n, first, last)
	}
	r := h.pack.requests[0]
	if r.Options["engines"] != "true" || r.Options["engines-host-ports"] != "7000-7009" ||
		r.Options["engines-node-ports"] != "32000-32009" {
		t.Errorf("options %v", r.Options)
	}

	// The project's engines: false wins over the user's true, and a flag
	// over both.
	h2 := newHarness(t, "localcloud")
	h2.write(filepath.Join(h2.env["XDG_CONFIG_HOME"], config.Dir, "config.yaml"), "clouds:\n  aws:\n    engines: true\n")
	h2.write(filepath.Join(h2.dir, config.ProjectFile), "clouds:\n  aws:\n    engines: false\n")
	h2.ok("start", "aws")
	if _, ok := h2.pack.requests[0].Options["engines"]; ok {
		t.Errorf("project's engines: false lost: %v", h2.pack.requests[0].Options)
	}
	h2.ok("stop", "aws")
	h2.ok("start", "aws", "-engines")
	if h2.pack.requests[1].Options["engines"] != "true" {
		t.Errorf("-engines lost: %v", h2.pack.requests[1].Options)
	}
}

func TestEnginesPoolRefused(t *testing.T) {
	for _, c := range []struct {
		env     string
		project string
		inErr   string
		envVal  string
		args    []string
	}{
		{args: []string{"-engines-host-ports", "4510-4519"}, inErr: "they map one for one"},
		{args: []string{"-engines-host-ports", "4510"}, inErr: "is not a port range"},
		{args: []string{"-engines-node-ports", "20510-20559"}, inErr: "outside the node port range"},
		{args: []string{"-engines-host-ports", "none"}, inErr: "set both to none"},
		{args: []string{"-engines-host-ports", "1-2000", "-engines-node-ports", "30000-31999"}, inErr: "at most 1000"},
		{args: []string{"-port", "4520"}, inErr: "host port 4520 is mapped twice"},
		{env: "LOCALCLOUD_ENGINES", envVal: "maybe", inErr: "LOCALCLOUD_ENGINES"},
		{project: "clouds:\n  aws:\n    enginesHostPorts: 9-1\n", inErr: "runs backwards"},
	} {
		h := newHarness(t, "localcloud")
		if c.env != "" {
			h.env[c.env] = c.envVal
		}
		if c.project != "" {
			h.write(filepath.Join(h.dir, config.ProjectFile), c.project)
		}
		code, _, errs := h.run(append([]string{"start", "aws"}, c.args...)...)
		if code == 0 || !strings.Contains(errs, c.inErr) {
			t.Errorf("%v %s %q: %d %q, want %q", c.args, c.env, c.project, code, errs, c.inErr)
		}
		if len(h.sessions.opened) != 0 {
			t.Errorf("%v: a session was opened", c.args)
		}
	}
}

// none maps no pool; the record and status say so.
func TestEnginesPoolNone(t *testing.T) {
	h := newHarness(t, "localaws")
	h.ok("start", "-engines-host-ports", "none", "-engines-node-ports", "none")
	if ports := h.sessions.opened[0].Ports; len(ports) != 1 {
		t.Errorf("ports %+v", ports)
	}
	if out := h.ok("status"); !strings.Contains(out, "engine ports: none") {
		t.Errorf("status: %q", out)
	}
}

// A cluster localcloud did not make keeps its ports: start and status say
// the pool is unknown.
func TestEnginesPoolOnAnExistingCluster(t *testing.T) {
	h := newHarness(t, "localaws")
	h.sessions.clusters["theirs"] = true
	_, _, errs := h.run("start", "-cluster", "theirs", "-engines")
	if !strings.Contains(errs, "engine port pool is unknown") || !strings.Contains(errs, "kind cannot add ports") {
		t.Errorf("start's notice: %q", errs)
	}
	if out := h.ok(
		"status",
	); !strings.Contains(
		out,
		"engine ports: unknown: localcloud did not make kind cluster theirs",
	) {
		t.Errorf("status: %q", out)
	}
}

// On docker there is no pool: engines=true alone.
func TestEnginesOnDocker(t *testing.T) {
	h := newHarness(t, "localaws")
	h.ok("start", "-runtime", "docker", "-engines", "-engines-host-ports", "5000-5049")
	r := h.pack.requests[0]
	if r.Options["engines"] != "true" || r.Options["engines-host-ports"] != "" {
		t.Errorf("options %v", r.Options)
	}
	if out := h.ok("status"); strings.Contains(out, "engine ports") {
		t.Errorf("status on docker: %q", out)
	}
}

const addonsProject = `clouds:
  fake: {}
addons:
  - name: eks
    options: {config: cluster.yaml}
  - name: extra
plugins:
  localcloud-io/cluster/addon/eks: ">= 0.1, < 0.2"
  cluster/addon/extra: "*"
`

// The add-ons are installed after the pack, in order, through an installer
// whose host requires the pack and the add-ons' plugins; stop leaves them,
// stop -v removes them.
func TestAddons(t *testing.T) {
	h := newHarness(t, "localcloud")
	h.write(filepath.Join(h.dir, config.ProjectFile), addonsProject)
	out := h.ok("start")
	if !strings.Contains(out, "add-ons ready: eks, extra") || strings.Contains(out, "already on the cluster") {
		t.Errorf("start: %q", out)
	}
	if len(h.addons.installed) != 1 ||
		!slices.Equal(h.addons.installed[0], []string{`eks{"config":"cluster.yaml"}`, "extra"}) {
		t.Errorf("installed %v", h.addons.installed)
	}
	if p := h.addons.plugins[0]; p["eks"] != ">= 0.1, < 0.2" || p["extra"] != "*" || len(p) != 2 {
		t.Errorf("plugins %v", p)
	}
	if r := h.addons.requires[0]; r["fake"] != config.DefaultPack {
		t.Errorf("requires %v", r)
	}
	if st := h.state().Clouds["fake"]; len(st.Addons) != 2 || st.Plugins["eks"] != ">= 0.1, < 0.2" {
		t.Errorf("record %+v", st)
	}
	if st := h.ok("status"); !strings.Contains(st, "add-ons localcloud installed: eks, extra") {
		t.Errorf("status: %q", st)
	}

	h.ok("stop", "-keep-cluster")
	if len(h.addons.uninstalled) != 0 {
		t.Errorf("stop without -v uninstalled %v", h.addons.uninstalled)
	}
	h.ok("start")
	// The project drops extra; the record keeps it, so stop -v removes it.
	h.write(filepath.Join(h.dir, config.ProjectFile),
		"clouds:\n  fake: {}\naddons:\n  - name: eks\nplugins:\n  cluster/addon/eks: \"*\"\n")
	h.ok("start")
	if st := h.state().Clouds["fake"]; len(st.Addons) != 2 || st.Addons[0].Name != "eks" ||
		len(st.Addons[0].Options) != 0 || st.Addons[1].Name != "extra" || st.Plugins["extra"] != "*" {
		t.Errorf("record after dropping extra %+v %v", st.Addons, st.Plugins)
	}
	out = h.ok("stop", "-v")
	if !strings.Contains(out, "add-ons uninstalled: eks, extra") {
		t.Errorf("stop -v: %q", out)
	}
	if len(h.addons.uninstalled) != 1 || !slices.Equal(h.addons.uninstalled[0], []string{"eks", "extra"}) {
		t.Errorf("uninstalled %v", h.addons.uninstalled)
	}
}

// An add-on someone else installed survives stop -v; localcloud's own is
// removed.
func TestStopVLeavesOthersAddons(t *testing.T) {
	h := newHarness(t, "localcloud")
	h.write(filepath.Join(h.dir, config.ProjectFile), addonsProject)
	h.addons.onCluster = map[string]bool{"extra": true} // someone else's
	out := h.ok("start")
	if !strings.Contains(out, "already on the cluster, so left to whoever installed them: extra") {
		t.Errorf("start: %q", out)
	}
	if st := h.state().Clouds["fake"]; len(st.Addons) != 1 || st.Addons[0].Name != "eks" ||
		len(st.Plugins) != 1 {
		t.Errorf("record %+v %v", st.Addons, st.Plugins)
	}
	// A second start finds eks there too, but eks stays localcloud's.
	h.ok("start")
	if st := h.state().Clouds["fake"]; len(st.Addons) != 1 || st.Addons[0].Name != "eks" {
		t.Errorf("record after a second start %+v", st.Addons)
	}
	out = h.ok("stop", "-v")
	if !strings.Contains(out, "add-ons uninstalled: eks") {
		t.Errorf("stop -v: %q", out)
	}
	if len(h.addons.uninstalled) != 1 || !slices.Equal(h.addons.uninstalled[0], []string{`eks{"config":"cluster.yaml"}`}) {
		t.Errorf("uninstalled %v", h.addons.uninstalled)
	}
	if !h.addons.onCluster["extra"] || h.addons.onCluster["eks"] {
		t.Errorf("on the cluster after stop -v: %v", h.addons.onCluster)
	}
}

func TestAddonsRefused(t *testing.T) {
	for project, inErr := range map[string]string{
		"clouds:\n  fake: {}\naddons:\n  - name: eks\n":                                  "pin its plugin under plugins",
		"clouds:\n  fake: {}\naddons:\n  - name: Bad/Name\n":                             "not a valid add-on name",
		"clouds:\n  fake: {}\naddons:\n  - name: a\n  - name: a\n":                       "listed twice",
		"clouds:\n  fake: {}\nplugins:\n  cloud/aws/pack: \"*\"\n":                       "not an add-on plugin's address",
		"clouds:\n  fake: {}\nplugins:\n  other-org/cluster/addon/eks: \"*\"\n":          "not an add-on plugin's address",
		"clouds:\n  fake: {}\naddons:\n  - {name: a, enabled: false, options: {x: 1}}\n": "never used",
	} {
		h := newHarness(t, "localcloud")
		h.write(filepath.Join(h.dir, config.ProjectFile), project)
		code, _, errs := h.run("start")
		if code == 0 || !strings.Contains(errs, inErr) {
			t.Errorf("%q: %d %q, want %q", project, code, errs, inErr)
		}
		if len(h.sessions.opened) != 0 {
			t.Errorf("%q: a session was opened", project)
		}
	}
	// Add-ons need a Kubernetes cluster.
	h := newHarness(t, "localcloud")
	h.write(filepath.Join(h.dir, config.ProjectFile), addonsProject)
	if code, _, errs := h.run("start", "-runtime", "docker"); code != 2 || !strings.Contains(errs, "runtime kind") {
		t.Errorf("add-ons on docker: %d %q", code, errs)
	}
}

// A shared cluster keeps its add-ons when one cloud stops with -v.
func TestAddonsKeptOnASharedCluster(t *testing.T) {
	h := newHarness(t, "localcloud")
	h.write(filepath.Join(h.dir, config.ProjectFile), strings.Replace(addonsProject, "  fake: {}\n",
		"  fake: {}\n  other: {}\n", 1))
	h.ok("start", "fake")
	h.ok("start", "other")
	_, _, errs := h.run("stop", "fake", "-v")
	if !strings.Contains(errs, "kept the add-ons: another cloud runs on kind cluster localcloud") ||
		len(h.addons.uninstalled) != 0 {
		t.Errorf("stop -v on a shared cluster: %q, %v", errs, h.addons.uninstalled)
	}
}
