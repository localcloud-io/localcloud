// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package conformance is the suite every cloud pack runs against itself: the
// contract of package pack, checked call by call on a real session.
//
// A pack runs it twice from its own tests: in process, against its Pack
// value, and dialed, against its built plugin binary (Launch), so the wire
// protocol is held to the same contract. The checks run in order on one
// session and leave nothing installed.
//
//	func TestConformance(t *testing.T) {
//		s := scratchSession(t) // the pack's own: docker, kind or existing
//		conformance.Run(t, conformance.Config{Cloud: "aws", Pack: mypack.New(), Session: s})
//	}
package conformance

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/blairham/cluster-providers/cluster"
	"github.com/blairham/plugin-registry/launch"

	"github.com/localcloud-io/localcloud/pack"
)

// Unknown is the service name the suite asks for to see it refused; no pack
// may offer it.
const Unknown = "no-such-service-conformance"

// Config is one conformance run.
type Config struct {
	// Pack is the pack under test.
	Pack pack.Pack
	// Session is the session it installs on. The caller owns it and closes it.
	Session cluster.Session
	// Options are passed in every Install the suite makes, such as the image
	// a pack's own CI built to run.
	Options map[string]string
	// Cloud is the cloud the pack must say it serves.
	Cloud string
	// Timeout bounds each check; zero is five minutes.
	Timeout time.Duration
}

// Failure is one check the pack failed.
type Failure struct {
	// Check is the check's name, as Checks lists it.
	Check string
	// Err is what was wrong.
	Err error
}

func (f Failure) String() string { return f.Check + ": " + f.Err.Error() }

// run is one run's state, shared by the checks in order.
type run struct {
	cfg  Config
	info pack.Info
}

type check struct {
	name string
	fn   func(r *run, ctx context.Context) error
}

var checks = []check{
	{"info", (*run).checkInfo},
	{"status-before-install", (*run).checkStatusEmpty},
	{"access-before-install", (*run).checkAccessRefused},
	{"install-refuses-unknown", (*run).checkInstallUnknown},
	{"install-defaults", (*run).checkInstallDefaults},
	{"install-again", (*run).checkInstallAgain},
	{"access", (*run).checkAccess},
	{"reset", (*run).checkReset},
	{"reset-refuses-unknown", (*run).checkResetUnknown},
	{"install-converges", (*run).checkConverge},
	{"uninstall", (*run).checkUninstall},
}

// Checks are the names of the checks, in the order they run.
func Checks() []string {
	names := make([]string, 0, len(checks))
	for _, c := range checks {
		names = append(names, c.name)
	}
	return names
}

// Check runs every check and returns the ones the pack failed; none is a
// pass. It stops early only when the configuration itself is unusable.
func Check(ctx context.Context, cfg Config) []Failure {
	if cfg.Pack == nil || cfg.Session == nil {
		return []Failure{{Check: "config", Err: errors.New("a run needs a Pack and a Session")}}
	}
	if err := pack.ValidCloud(cfg.Cloud); err != nil {
		return []Failure{{Check: "config", Err: err}}
	}
	r := &run{cfg: cfg}
	var failed []Failure
	for _, c := range checks {
		if err := r.do(ctx, c); err != nil {
			failed = append(failed, Failure{Check: c.name, Err: err})
		}
	}
	return failed
}

// Run runs the checks as subtests of t, one each, in order.
func Run(t *testing.T, cfg Config) {
	t.Helper()
	if cfg.Pack == nil || cfg.Session == nil {
		t.Fatal("conformance: a run needs a Pack and a Session")
	}
	if err := pack.ValidCloud(cfg.Cloud); err != nil {
		t.Fatal(err)
	}
	r := &run{cfg: cfg}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			if err := r.do(t.Context(), c); err != nil {
				t.Error(err)
			}
		})
	}
}

// Launch dials the pack binary at path for cloud, with env added to its
// environment, and stops it when t ends: the dialed half of a pack's
// conformance run.
func Launch(t *testing.T, cloud, path string, env ...string) pack.Pack {
	t.Helper()
	// No SocketDir: a test's temporary directory is longer than a unix
	// socket path may be on macOS.
	m := launch.New(launch.Options{Host: "localcloud-conformance"})
	t.Cleanup(m.Close)
	p, _, err := pack.Dial(t.Context(), m, cloud, path, env...)
	if err != nil {
		t.Fatalf("conformance: launching %s: %v", path, err)
	}
	return p
}

func (r *run) do(ctx context.Context, c check) error {
	timeout := r.cfg.Timeout
	if timeout == 0 {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return c.fn(r, ctx)
}

// request is an Install request for services (none: the defaults), with
// the run's options.
func (r *run) request(services ...string) pack.Request {
	return pack.Request{Services: services, Options: r.cfg.Options}
}

var serviceName = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

func (r *run) checkInfo(ctx context.Context) error {
	info, err := r.cfg.Pack.Info(ctx)
	if err != nil {
		return fmt.Errorf("Info: %w", err)
	}
	r.info = info
	var errs []error
	if info.Cloud != r.cfg.Cloud {
		errs = append(errs, fmt.Errorf("Info names cloud %q, want %q", info.Cloud, r.cfg.Cloud))
	}
	if info.Name == "" {
		errs = append(errs, errors.New("Info has no name"))
	}
	if info.Version == "" {
		errs = append(errs, errors.New("Info has no version"))
	}
	if len(info.Services) == 0 {
		errs = append(errs, errors.New("Info lists no services"))
	}
	seen := map[string]bool{}
	for _, s := range info.Services {
		switch {
		case !serviceName.MatchString(s.Name):
			errs = append(errs, fmt.Errorf("service %q: a name is lowercase letters, digits and single hyphens", s.Name))
		case s.Name == Unknown:
			errs = append(errs, fmt.Errorf("service %q is the name the suite reserves", s.Name))
		case seen[s.Name]:
			errs = append(errs, fmt.Errorf("service %q is listed twice", s.Name))
		}
		seen[s.Name] = true
	}
	if len(info.Services) > 0 && len(info.Defaults()) == 0 {
		errs = append(errs, errors.New("no service is a default, so an empty Request installs nothing"))
	}
	return errors.Join(errs...)
}

func (r *run) status(ctx context.Context) (pack.Status, error) {
	st, err := r.cfg.Pack.Status(ctx, r.cfg.Session)
	if err != nil {
		return st, fmt.Errorf("Status: %w", err)
	}
	return st, nil
}

func (r *run) checkStatusEmpty(ctx context.Context) error {
	st, err := r.status(ctx)
	if err != nil {
		return err
	}
	if len(st.Services) != 0 {
		return fmt.Errorf("nothing is installed, but Status lists %v", st.Names())
	}
	return nil
}

func (r *run) checkAccessRefused(ctx context.Context) error {
	if _, err := r.cfg.Pack.Access(ctx, r.cfg.Session); err == nil {
		return errors.New("nothing is installed, but Access succeeded")
	}
	return nil
}

func (r *run) checkInstallUnknown(ctx context.Context) error {
	if _, err := r.cfg.Pack.Install(ctx, r.cfg.Session, r.request(Unknown)); err == nil {
		return fmt.Errorf("Install of service %q succeeded", Unknown)
	}
	return r.checkStatusEmpty(ctx)
}

// installed checks that a successful Install returned exactly want, all
// ready, and that Status agrees.
func (r *run) installed(ctx context.Context, got pack.Status, want []string) error {
	if !slices.Equal(got.Names(), want) {
		return fmt.Errorf("Install returned services %v, want %v (in Info's order)", got.Names(), want)
	}
	var errs []error
	for _, s := range got.Services {
		if !s.Ready {
			errs = append(errs, fmt.Errorf("service %s returned from Install not ready: %s", s.Name, s.Message))
		}
		if s.Endpoint == "" {
			errs = append(errs, fmt.Errorf("service %s has no endpoint", s.Name))
		}
	}
	st, err := r.status(ctx)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	if !slices.Equal(st.Names(), want) {
		errs = append(errs, fmt.Errorf("after Install, Status lists %v, want %v", st.Names(), want))
	}
	return errors.Join(errs...)
}

func (r *run) checkInstallDefaults(ctx context.Context) error {
	st, err := r.cfg.Pack.Install(ctx, r.cfg.Session, r.request())
	if err != nil {
		return fmt.Errorf("Install of the defaults: %w", err)
	}
	return r.installed(ctx, st, r.info.Defaults())
}

func (r *run) checkInstallAgain(ctx context.Context) error {
	st, err := r.cfg.Pack.Install(ctx, r.cfg.Session, r.request())
	if err != nil {
		return fmt.Errorf("a second Install of the defaults: %w", err)
	}
	return r.installed(ctx, st, r.info.Defaults())
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func (r *run) checkAccess(ctx context.Context) error {
	a, err := r.cfg.Pack.Access(ctx, r.cfg.Session)
	if err != nil {
		return fmt.Errorf("Access: %w", err)
	}
	if len(a.Env) == 0 {
		return errors.New("Access returned no environment")
	}
	var errs []error
	for k, v := range a.Env {
		if !envName.MatchString(k) {
			errs = append(errs, fmt.Errorf("Access: %q is not an environment variable name", k))
		}
		if v == "" {
			errs = append(errs, fmt.Errorf("Access: %s is empty", k))
		}
	}
	return errors.Join(errs...)
}

func (r *run) checkReset(ctx context.Context) error {
	if err := r.cfg.Pack.Reset(ctx, r.cfg.Session, nil); err != nil {
		return fmt.Errorf("Reset of everything: %w", err)
	}
	defaults := r.info.Defaults()
	if len(defaults) == 0 {
		return nil
	}
	if err := r.cfg.Pack.Reset(ctx, r.cfg.Session, defaults[:1]); err != nil {
		return fmt.Errorf("Reset of %s: %w", defaults[0], err)
	}
	st, err := r.status(ctx)
	if err != nil {
		return err
	}
	if !slices.Equal(st.Names(), defaults) {
		return fmt.Errorf("Reset changed what is installed: Status lists %v, want %v", st.Names(), defaults)
	}
	return nil
}

func (r *run) checkResetUnknown(ctx context.Context) error {
	if err := r.cfg.Pack.Reset(ctx, r.cfg.Session, []string{Unknown}); err == nil {
		return fmt.Errorf("Reset of service %q succeeded", Unknown)
	}
	return nil
}

// checkConverge installs only the last service Info lists: whatever else
// is installed must go.
func (r *run) checkConverge(ctx context.Context) error {
	if len(r.info.Services) == 0 {
		return errors.New("Info lists no services")
	}
	last := r.info.Services[len(r.info.Services)-1].Name
	st, err := r.cfg.Pack.Install(ctx, r.cfg.Session, r.request(last))
	if err != nil {
		return fmt.Errorf("Install of %s alone: %w", last, err)
	}
	return r.installed(ctx, st, []string{last})
}

func (r *run) checkUninstall(ctx context.Context) error {
	if err := r.cfg.Pack.Uninstall(ctx, r.cfg.Session); err != nil {
		return fmt.Errorf("Uninstall: %w", err)
	}
	if err := r.checkStatusEmpty(ctx); err != nil {
		return fmt.Errorf("after Uninstall: %w", err)
	}
	if err := r.cfg.Pack.Uninstall(ctx, r.cfg.Session); err != nil {
		return fmt.Errorf("a second Uninstall: %w", err)
	}
	return nil
}
