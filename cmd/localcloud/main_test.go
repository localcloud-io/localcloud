// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/blairham/plugin-registry/launch"

	"github.com/localcloud-io/localcloud/internal/config"
	"github.com/localcloud-io/localcloud/internal/packs"
	"github.com/localcloud-io/localcloud/internal/runtime"
	"github.com/localcloud-io/localcloud/pack"
)

// TestMain serves the fake pack when a test launches this binary as the
// "fake" cloud's plugin, so TestDialedPack crosses the real wire.
func TestMain(m *testing.M) {
	if pack.Launched("fake") {
		pack.Serve("fake", newFakePack())
		return
	}
	os.Exit(m.Run())
}

// harness is an app on fakes, in a temporary home and project directory.
type harness struct {
	t        *testing.T
	sessions *fakeSessions
	pack     *fakePack
	launcher *fakeLauncher
	addons   *fakeAddons
	env      map[string]string
	dir      string
	name     string
}

func newHarness(t *testing.T, name string) *harness {
	t.Helper()
	home := t.TempDir()
	h := &harness{
		t: t, name: name, dir: t.TempDir(),
		sessions: newFakeSessions(), pack: newFakePack(), addons: &fakeAddons{},
		env: map[string]string{
			"HOME": home, "XDG_CONFIG_HOME": filepath.Join(home, "config"),
			"XDG_STATE_HOME": filepath.Join(home, "state"),
		},
	}
	h.launcher = &fakeLauncher{p: h.pack}
	return h
}

func (h *harness) app(stdout, stderr *bytes.Buffer) *app {
	a := &app{
		stdout: stdout, stderr: stderr,
		env:      func(k string) string { return h.env[k] },
		name:     h.name,
		cloud:    aliases[h.name],
		dir:      h.dir,
		stateDir: filepath.Join(h.env["XDG_STATE_HOME"], config.Dir),
		sessions: h.sessions,
		launch:   h.launcher.launcher,
		addons:   h.addons.installer,
		openURL:  func(context.Context, string) error { return nil },
	}
	return a
}

// run runs args and returns the exit code, stdout and stderr.
func (h *harness) run(args ...string) (int, string, string) {
	h.t.Helper()
	var out, errb bytes.Buffer
	code := h.app(&out, &errb).run(args)
	return code, out.String(), errb.String()
}

// ok runs args and fails the test unless they succeed.
func (h *harness) ok(args ...string) string {
	h.t.Helper()
	code, out, errs := h.run(args...)
	if code != 0 {
		h.t.Fatalf("%s %v = %d\nstdout: %s\nstderr: %s", h.name, args, code, out, errs)
	}
	return out
}

func (h *harness) write(path, content string) {
	h.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) state() *runtime.State {
	h.t.Helper()
	st, err := runtime.LoadState(filepath.Join(h.env["XDG_STATE_HOME"], config.Dir))
	if err != nil {
		h.t.Fatal(err)
	}
	return st
}

func TestRun(t *testing.T) {
	cases := []struct {
		name, out, inErr string
		args             []string
		code             int
	}{
		{name: "localcloud", args: []string{"version"}, code: 0, out: "localcloud dev"},
		{name: "localcloud", args: []string{"--version"}, code: 0, out: "localcloud dev"},
		{name: "localcloud", args: []string{"help"}, code: 0, out: "localcloud start <cloud>"},
		{name: "localcloud", args: nil, code: 2, inErr: "usage:"},
		{name: "localcloud", args: []string{"nope"}, code: 2, inErr: `unknown command "nope"`},
		{name: "localcloud", args: []string{"start"}, code: 2, inErr: "name a cloud"},
		{name: "localcloud", args: []string{"start", "Not_A_Cloud"}, code: 2, inErr: "lowercase letters"},
		{name: "localcloud", args: []string{"start", "-nope"}, code: 2, inErr: "flag provided but not defined"},
		{name: "localaws", args: []string{"version"}, code: 0, out: "localaws dev"},
		{name: "localaws", args: []string{"help"}, code: 0, out: "localaws start [flags]"},
		{name: "localaws", args: []string{"help"}, code: 0, out: "LOCALAWS_* variables"},
		{name: "localaws", args: []string{"enable"}, code: 2, inErr: "name the services"},
	}
	for _, c := range cases {
		code, out, errs := newHarness(t, c.name).run(c.args...)
		if code != c.code {
			t.Errorf("%s %q = %d, want %d (stderr %q)", c.name, c.args, code, c.code, errs)
		}
		if !strings.Contains(out, c.out) || !strings.Contains(errs, c.inErr) {
			t.Errorf("%s %q: stdout %q, stderr %q", c.name, c.args, out, errs)
		}
	}
}

// A cloud's whole life on kind: start makes the cluster with the cloud's
// port mapped and installs; status, env, enable, disable and reset act on
// it; stop uninstalls and deletes the cluster it made.
func TestLifecycleOnKind(t *testing.T) {
	h := newHarness(t, "localcloud")
	h.write(
		filepath.Join(h.dir, config.ProjectFile),
		"clouds:\n  fake:\n    port: 7777\n    options: {node-port: \"30777\", tier: gold}\n",
	)

	out := h.ok("start", "-cluster", "scratch")
	if !strings.Contains(out, "fake is running 2 services on kind cluster scratch at http://localhost:9999") {
		t.Errorf("start: %q", out)
	}
	if !strings.Contains(out, `eval "$(localcloud env fake)"`) {
		t.Errorf("start: no env hint in %q", out)
	}
	t0 := h.sessions.opened[0]
	if t0.Runtime != "kind" || t0.Cluster != "scratch" || len(t0.Ports) != 1 ||
		t0.Ports[0].HostPort != 7777 || t0.Ports[0].ContainerPort != 30777 {
		t.Errorf("start opened %+v", t0)
	}
	if r := h.pack.requests[0]; len(r.Services) != 0 || r.Options["port"] != "7777" ||
		r.Options["node-port"] != "30777" || r.Options["tier"] != "gold" {
		t.Errorf("install request %+v", r)
	}
	if got := h.launcher.requires[0]["fake"]; got != config.DefaultPack {
		t.Errorf("pack constraint %q", got)
	}

	// The cluster comes from the record now, not the default.
	if out := h.ok("status"); !strings.Contains(out, "fake on kind cluster scratch") || !strings.Contains(out, "alpha") {
		t.Errorf("status: %q", out)
	}
	var js struct {
		Cloud, Runtime, Cluster string
		Services                []pack.ServiceStatus
	}
	if err := json.Unmarshal(
		[]byte(h.ok("status", "fake", "-json")),
		&js,
	); err != nil || js.Cluster != "scratch" ||
		len(js.Services) != 2 {
		t.Errorf("status -json: %+v, %v", js, err)
	}
	if out := h.ok("env"); out != "export FAKE_ENDPOINT='http://localhost:9999'\nexport FAKE_KEY='it'\\''s'\n" {
		t.Errorf("env: %q", out)
	}
	if out := h.ok("enable", "gamma"); out != "running: alpha, beta, gamma\n" {
		t.Errorf("enable: %q", out)
	}
	if out := h.ok("disable", "alpha"); out != "running: beta, gamma\n" {
		t.Errorf("disable: %q", out)
	}
	// enable and disable reinstall with start's options.
	if r := h.pack.requests[len(h.pack.requests)-1]; r.Options["port"] != "7777" || r.Options["tier"] != "gold" {
		t.Errorf("disable's request %+v", r)
	}
	if code, _, errs := h.run("disable", "beta", "gamma"); code != 2 || !strings.Contains(errs, "no service running") {
		t.Errorf("disabling everything: %d %q", code, errs)
	}
	h.ok("reset", "beta")
	h.ok("reset")
	if !slices.Equal(h.pack.resets[0], []string{"beta"}) || len(h.pack.resets[1]) != 0 {
		t.Errorf("resets %v", h.pack.resets)
	}
	if out := h.ok("console"); out != "http://localhost:9999\n" {
		t.Errorf("console: %q", out)
	}
	if out := h.ok("services"); !strings.Contains(out, "alpha    true     the first") {
		t.Errorf("services: %q", out)
	}

	if out := h.ok(
		"stop",
	); !strings.Contains(out, "fake stopped") ||
		!strings.Contains(out, "deleted kind cluster scratch") {
		t.Errorf("stop: %q", out)
	}
	if !slices.Equal(h.sessions.deleted, []string{"scratch"}) || len(h.state().Clouds) != 0 {
		t.Errorf("after stop: deleted %v, state %v", h.sessions.deleted, h.state().Clouds)
	}
	if code, _, errs := h.run("status"); code != 1 || !strings.Contains(errs, "not running") {
		t.Errorf("status after stop: %d %q", code, errs)
	}
}

// On docker there is no cluster, no node port and nothing to delete.
func TestDockerRuntime(t *testing.T) {
	h := newHarness(t, "localcloud")
	h.ok("start", "fake", "-runtime", "docker", "-port", "8888", "-services", "gamma", "-set", "node-port=1")
	if t0 := h.sessions.opened[0]; t0.Runtime != "docker" || t0.Cluster != "" || len(t0.Ports) != 0 {
		t.Errorf("opened %+v", t0)
	}
	r := h.pack.requests[0]
	if _, ok := r.Options["node-port"]; ok || r.Options["port"] != "8888" || !slices.Equal(r.Services, []string{"gamma"}) {
		t.Errorf("request %+v", r)
	}
	if code, _, errs := h.run(
		"start",
		"fake",
		"-runtime",
		"kind",
	); code != 1 ||
		!strings.Contains(errs, "already runs on docker") {
		t.Errorf("start elsewhere: %d %q", code, errs)
	}
	h.ok("stop", "fake")
	if len(h.sessions.deleted) != 0 {
		t.Errorf("docker stop deleted %v", h.sessions.deleted)
	}
}

// stop and logs find the cluster the configuration names when start's
// record is gone (localcloud-io/localcloud-aws#48), and stop deletes a
// cluster localcloud made, but keeps one with -keep-cluster.
func TestStopHonorsTheConfiguredCluster(t *testing.T) {
	h := newHarness(t, "localaws")
	h.write(filepath.Join(h.env["XDG_CONFIG_HOME"], "localcloud", "config.yaml"), "cluster: mine\n")
	h.ok("start")
	if err := os.Remove(filepath.Join(h.env["XDG_STATE_HOME"], config.Dir, "state.json")); err != nil {
		t.Fatal(err)
	}
	h.ok("stop", "-keep-cluster")
	last := h.sessions.opened[len(h.sessions.opened)-1]
	if last.Cluster != "mine" || len(h.sessions.deleted) != 0 {
		t.Errorf("stop opened %+v, deleted %v", last, h.sessions.deleted)
	}
	if out := h.ok("stop"); !strings.Contains(out, "aws stopped") || !slices.Equal(h.sessions.deleted, []string{"mine"}) {
		t.Errorf("second stop: %q, deleted %v", out, h.sessions.deleted)
	}
}

// Two clouds on one cluster: stopping one keeps the cluster.
func TestSharedClusterIsKept(t *testing.T) {
	h := newHarness(t, "localcloud")
	h.write(filepath.Join(h.dir, config.ProjectFile), "clouds:\n  fake: {}\n  aws: {}\n")
	h.ok("start", "fake")
	h.ok("start", "aws")
	// aws's well-known port, then its engines' pool, one for one.
	if ports := h.sessions.opened[0].Ports; len(ports) != 51 || ports[0].HostPort != 4566 ||
		ports[0].ContainerPort != 30566 || ports[1].HostPort != 4510 || ports[1].ContainerPort != 30510 ||
		ports[50].HostPort != 4559 || ports[50].ContainerPort != 30559 {
		t.Errorf("the cluster's ports %+v: want aws's well-known mapping and pool", ports)
	}
	if code, _, errs := h.run("status"); code != 2 || !strings.Contains(errs, "name a cloud") {
		t.Errorf("status with two clouds: %d %q", code, errs)
	}
	h.ok("stop", "fake")
	if len(h.sessions.deleted) != 0 {
		t.Errorf("deleted %v while aws runs there", h.sessions.deleted)
	}
	h.ok("stop", "aws")
	if !slices.Equal(h.sessions.deleted, []string{"localcloud"}) {
		t.Errorf("deleted %v", h.sessions.deleted)
	}
}

// The localaws alias reads localaws's old files and variables when
// localcloud's are absent, and says so.
func TestAliasReadsLegacyConfiguration(t *testing.T) {
	h := newHarness(t, "localaws")
	h.write(filepath.Join(h.dir, ".localaws.yaml"), "services: [s3, sqs]\n")
	h.write(filepath.Join(h.env["XDG_CONFIG_HOME"], "localaws", "config.yaml"),
		"listen: \":4570\"\nimage: example/gw:dev\ncluster: old\nlogFormat: json\n")
	h.env["LOCALAWS_ENDPOINT"] = "http://gw.test:4570/"
	code, out, errs := h.run("start")
	if code != 0 {
		t.Fatalf("start: %d %s %s", code, out, errs)
	}
	if !strings.Contains(errs, "read "+filepath.Join(h.dir, ".localaws.yaml")) ||
		!strings.Contains(errs, "localaws/config.yaml") {
		t.Errorf("no notices: %q", errs)
	}
	r := h.pack.requests[0]
	if !slices.Equal(r.Services, []string{"s3", "sqs"}) || r.Options["port"] != "4570" ||
		r.Options["node-port"] != "30566" ||
		r.Options["image"] != "example/gw:dev" ||
		r.Options["endpoint"] != "http://gw.test:4570" {
		t.Errorf("request %+v", r)
	}
	if t0 := h.sessions.opened[0]; t0.Cluster != "old" || t0.Ports[0].HostPort != 4570 {
		t.Errorf("opened %+v", t0)
	}
	if !strings.Contains(out, `eval "$(localaws env)"`) {
		t.Errorf("hint: %q", out)
	}
}

// localcloud's own configuration wins over the legacy files, and its
// variables over everything but flags.
func TestPrecedence(t *testing.T) {
	h := newHarness(t, "localaws")
	h.write(filepath.Join(h.dir, ".localaws.yaml"), "services: [s3]\n")
	h.write(filepath.Join(h.dir, config.ProjectFile), "runtime: docker\nclouds:\n  aws:\n    services: [sqs]\n")
	h.env["LOCALAWS_SERVICES"] = "kms"
	h.env["LOCALCLOUD_SERVICES"] = "sns"
	h.ok("start")
	if r := h.pack.requests[0]; !slices.Equal(r.Services, []string{"sns"}) {
		t.Errorf("services %v, want LOCALCLOUD_SERVICES's", r.Services)
	}
	if h.sessions.opened[0].Runtime != "docker" {
		t.Errorf("runtime %q", h.sessions.opened[0].Runtime)
	}
	h.ok("stop")
	h.env["LOCALAWS_RUNTIME"] = "process"
	if code, _, errs := h.run("start"); code != 1 || !strings.Contains(errs, "process is gone") {
		t.Errorf("LOCALAWS_RUNTIME=process: %d %q", code, errs)
	}
}

// init writes the project file and pins nothing for a project without
// clouds; it refuses a cloud the existing file does not name.
func TestInitWritesTheProjectFile(t *testing.T) {
	h := newHarness(t, "localcloud")
	if code, _, errs := h.run("init"); code != 2 || !strings.Contains(errs, "name the clouds") {
		t.Errorf("init with nothing: %d %q", code, errs)
	}
	if err := writeProject(filepath.Join(h.dir, config.ProjectFile), []string{"aws"}); err != nil {
		t.Fatal(err)
	}
	l, err := config.Load(h.dir, func(k string) string { return h.env[k] })
	if err != nil || !slices.Equal(l.Clouds(), []string{"aws"}) {
		t.Errorf("written file loads as %v, %v", l, err)
	}
	if code, _, errs := h.run("init", "gcp"); code != 1 || !strings.Contains(errs, "does not name gcp") {
		t.Errorf("init gcp: %d %q", code, errs)
	}
}

// The pack crosses the real plugin wire: this test binary, launched as
// the fake cloud's pack, answers Info through pack.Dial.
func TestDialedPack(t *testing.T) {
	m := launch.New(launch.Options{Host: packs.HostName})
	t.Cleanup(m.Close)
	p, _, err := pack.Dial(context.Background(), m, "fake", os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, "localcloud")
	h.launcher.p = p
	if out := h.ok("services", "fake"); !strings.Contains(out, "gamma") {
		t.Errorf("services: %q", out)
	}
}
