// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package addons

import (
	"context"
	"errors"

	"github.com/blairham/cluster-providers/cluster"
)

// sessionProvider is the name the session's provider is registered under
// in the runtime: the runtime's Up installs add-ons on the session
// localcloud opened itself, through a provider that is only that session.
const sessionProvider = "localcloud-session"

// errNoSession is the session provider's answer when no Install is under
// way, and to anything that would change the cluster.
var errNoSession = errors.New("addons: the cluster is localcloud's own session; nothing else is done to it here")

// sessionDriver makes the provider that lends the runtime the session an
// Install was given.
type sessionDriver struct {
	s cluster.Session
}

func (d *sessionDriver) Name() string { return sessionProvider }
func (d *sessionDriver) Options() any { return nil }

func (d *sessionDriver) Open(context.Context, any, cluster.Settings) (cluster.Provider, error) {
	return &sessionProv{d: d}, nil
}

// sessionProv finds the one cluster the session is, opens it as a session
// whose Close leaves localcloud's open, and changes nothing.
type sessionProv struct {
	d *sessionDriver
}

func (p *sessionProv) Name() string { return sessionProvider }

func (p *sessionProv) info(ref cluster.Ref) (*cluster.Info, error) {
	if p.d.s == nil {
		return nil, errNoSession
	}
	return &cluster.Info{Ref: ref, Provider: sessionProvider}, nil
}

func (p *sessionProv) Lookup(_ context.Context, ref cluster.Ref) (*cluster.Info, error) {
	return p.info(ref)
}

func (p *sessionProv) Ensure(_ context.Context, req cluster.Request) (*cluster.Info, error) {
	return p.info(req.Ref)
}

func (p *sessionProv) Delete(context.Context, cluster.Ref) error { return errNoSession }

func (p *sessionProv) Open(context.Context, cluster.Ref) (cluster.Session, error) {
	if p.d.s == nil {
		return nil, errNoSession
	}
	return lent{p.d.s}, nil
}

func (p *sessionProv) Describe(context.Context, cluster.Ref) (*cluster.Description, error) {
	return nil, errNoSession
}

func (p *sessionProv) Grant(context.Context, cluster.Ref, cluster.Grant) error { return errNoSession }

func (p *sessionProv) Revoke(context.Context, cluster.Ref, cluster.Grant) error { return errNoSession }

func (p *sessionProv) Grants(context.Context, cluster.Ref) ([]cluster.Grant, error) {
	return nil, errNoSession
}

// lent is localcloud's session, lent to the runtime: closing it leaves it
// open for localcloud.
type lent struct {
	cluster.Session
}

func (lent) Close() error { return nil }
