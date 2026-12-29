// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package runtime opens the sessions clouds run on, through
// cluster-providers: a kind cluster localcloud makes (the default), or this
// machine's Docker daemon. It never writes ~/.kube/config and never changes
// the current kube or docker context: the kind provider keeps its
// kubeconfig in localcloud's state directory.
package runtime

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/blairham/cluster-providers/cluster"
	"github.com/blairham/cluster-providers/docker"
	"github.com/blairham/cluster-providers/kind"

	"github.com/localcloud-io/localcloud/internal/config"
)

// Owner marks what localcloud creates: the kind clusters it makes and,
// by the packs' convention, the workloads they run
// (app.kubernetes.io/managed-by on Kubernetes, io.localcloud.managed-by on
// Docker).
const Owner = "localcloud"

// ErrNotRunning reports a target whose cluster does not exist.
var ErrNotRunning = errors.New("not running")

// Target is where a cloud runs.
type Target struct {
	// Runtime is config.RuntimeKind or config.RuntimeDocker.
	Runtime string `json:"runtime"`
	// Cluster is the kind cluster's name; unused on docker.
	Cluster string `json:"cluster,omitempty"`
	// Ports are the ports a kind cluster publishes when it is made: the
	// host port and the node port behind it.
	Ports []kind.Port `json:"-"`
}

func (t Target) String() string {
	if t.Runtime == config.RuntimeKind {
		return "kind cluster " + t.Cluster
	}
	return t.Runtime
}

// Sessions opens and removes targets' sessions.
type Sessions interface {
	// Open returns the target's session. With create it makes the
	// cluster if it is missing and reports whether it did; without, a
	// missing cluster is ErrNotRunning.
	Open(ctx context.Context, t Target, create bool) (s cluster.Session, created bool, err error)
	// Delete removes the cluster localcloud made for t; a missing one is
	// not an error, and docker has none.
	Delete(ctx context.Context, t Target) error
}

// Providers is Sessions on the real providers.
type Providers struct {
	// StateDir is localcloud's state directory; the kind provider keeps
	// its kubeconfigs under it.
	StateDir string
	// Env is the environment of what the providers start (the kind
	// library's container runtime calls) and where the Docker provider
	// finds the daemon (DOCKER_HOST, the Docker context).
	Env []string
}

var _ Sessions = (*Providers)(nil)

func (p *Providers) provider(t Target) (cluster.Provider, cluster.Ref, error) {
	switch t.Runtime {
	case config.RuntimeKind:
		prov, err := kind.New(kind.Options{Ports: t.Ports}, cluster.Settings{
			Owner:    Owner,
			StateDir: filepath.Join(p.StateDir, "kind"),
			Env:      p.Env,
		})
		return prov, cluster.Ref{Name: t.Cluster}, err
	case config.RuntimeDocker:
		prov, err := docker.New(docker.Options{}, p.Env)
		return prov, cluster.Ref{Name: docker.DefaultName()}, err
	default:
		return nil, cluster.Ref{}, fmt.Errorf("runtime %q is not one of kind, docker", t.Runtime)
	}
}

// Open implements Sessions.
func (p *Providers) Open(ctx context.Context, t Target, create bool) (cluster.Session, bool, error) {
	prov, ref, err := p.provider(t)
	if err != nil {
		return nil, false, err
	}
	created := false
	if t.Runtime == config.RuntimeKind {
		if created, err = ensureCluster(ctx, prov, ref, t, create); err != nil {
			return nil, false, err
		}
	}
	s, err := prov.Open(ctx, ref)
	if err != nil {
		return nil, created, err
	}
	return s, created, nil
}

// ensureCluster makes the cluster with create, reporting whether it did;
// without, a missing cluster is ErrNotRunning.
func ensureCluster(ctx context.Context, prov cluster.Provider, ref cluster.Ref, t Target, create bool) (bool, error) {
	if create {
		info, err := prov.Ensure(ctx, cluster.Request{Ref: ref})
		if err != nil {
			return false, err
		}
		return info.Created, nil
	}
	_, err := prov.Lookup(ctx, ref)
	if errors.Is(err, cluster.ErrNotFound) {
		return false, fmt.Errorf("%s: %w", t, ErrNotRunning)
	}
	return false, err
}

// Delete implements Sessions.
func (p *Providers) Delete(ctx context.Context, t Target) error {
	if t.Runtime != config.RuntimeKind {
		return nil
	}
	prov, ref, err := p.provider(t)
	if err != nil {
		return err
	}
	return prov.Delete(ctx, ref)
}
