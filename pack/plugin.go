// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package pack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/blairham/cluster-providers/cluster"
	"github.com/blairham/cluster-providers/plugin/session"
	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"

	"github.com/localcloud-io/localcloud/pack/packv0"
)

// Plugin is the go-plugin adapter of the pack protocol. A pack's binary
// serves it with Impl set (Serve does that); a host dispenses it to get a
// Pack (Dial does that).
type Plugin struct {
	goplugin.NetRPCUnsupportedPlugin
	// Impl is the pack, on the plugin's side.
	Impl Pack
}

// GRPCServer implements goplugin.GRPCPlugin.
func (p *Plugin) GRPCServer(broker *goplugin.GRPCBroker, s *grpc.Server) error {
	if p.Impl == nil {
		return errors.New("pack: the plugin has no pack to serve")
	}
	packv0.RegisterPackServer(s, &server{impl: p.Impl, broker: broker})
	return nil
}

// GRPCClient implements goplugin.GRPCPlugin.
func (p *Plugin) GRPCClient(_ context.Context, broker *goplugin.GRPCBroker, c *grpc.ClientConn) (any, error) {
	return &client{c: packv0.NewPackClient(c), broker: broker}, nil
}

// server is a Pack served on a plugin connection.
type server struct {
	packv0.UnimplementedPackServer
	impl   Pack
	broker *goplugin.GRPCBroker
}

// withSession reaches the session c carries and runs f with it.
func (s *server) withSession(c *packv0.Call, f func(cluster.Session) error) error {
	d, err := session.Unmarshal(c.GetSession())
	if err != nil {
		return fmt.Errorf("pack: the call's session: %w", err)
	}
	sess, closeConn, err := session.Receive(s.broker, d)
	if err != nil {
		return fmt.Errorf("pack: the call's session: %w", err)
	}
	defer closeConn() //nolint:errcheck // the call's result is what matters
	return f(sess)
}

func reply(v any) (*packv0.JSON, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return &packv0.JSON{Json: b}, nil
}

func (s *server) Info(ctx context.Context, _ *packv0.Empty) (*packv0.JSON, error) {
	info, err := s.impl.Info(ctx)
	if err != nil {
		return nil, err
	}
	return reply(info)
}

func (s *server) Install(ctx context.Context, c *packv0.Call) (*packv0.JSON, error) {
	var r Request
	if err := json.Unmarshal(c.GetJson(), &r); err != nil {
		return nil, fmt.Errorf("pack: the install request: %w", err)
	}
	var st Status
	err := s.withSession(c, func(sess cluster.Session) (err error) {
		st, err = s.impl.Install(ctx, sess, r)
		return err
	})
	if err != nil {
		return nil, err
	}
	return reply(st)
}

func (s *server) Status(ctx context.Context, c *packv0.Call) (*packv0.JSON, error) {
	var st Status
	err := s.withSession(c, func(sess cluster.Session) (err error) {
		st, err = s.impl.Status(ctx, sess)
		return err
	})
	if err != nil {
		return nil, err
	}
	return reply(st)
}

func (s *server) Reset(ctx context.Context, c *packv0.Call) (*packv0.Empty, error) {
	var services []string
	if len(c.GetJson()) > 0 {
		if err := json.Unmarshal(c.GetJson(), &services); err != nil {
			return nil, fmt.Errorf("pack: the services to reset: %w", err)
		}
	}
	err := s.withSession(c, func(sess cluster.Session) error { return s.impl.Reset(ctx, sess, services) })
	if err != nil {
		return nil, err
	}
	return &packv0.Empty{}, nil
}

func (s *server) Uninstall(ctx context.Context, c *packv0.Call) (*packv0.Empty, error) {
	err := s.withSession(c, func(sess cluster.Session) error { return s.impl.Uninstall(ctx, sess) })
	if err != nil {
		return nil, err
	}
	return &packv0.Empty{}, nil
}

func (s *server) Access(ctx context.Context, c *packv0.Call) (*packv0.JSON, error) {
	var a Access
	err := s.withSession(c, func(sess cluster.Session) (err error) {
		a, err = s.impl.Access(ctx, sess)
		return err
	})
	if err != nil {
		return nil, err
	}
	return reply(a)
}

// client is a launched pack, as a Pack.
type client struct {
	c      packv0.PackClient
	broker *goplugin.GRPCBroker
}

var _ Pack = (*client)(nil)

// call lends s for the length of one call and makes it with arg as JSON.
func (c *client) call(s cluster.Session, arg any, f func(*packv0.Call) error) error {
	d, stop, err := session.Lend(c.broker, s)
	if err != nil {
		return fmt.Errorf("pack: lending the session: %w", err)
	}
	defer stop()
	b, err := session.Marshal(d)
	if err != nil {
		return fmt.Errorf("pack: lending the session: %w", err)
	}
	call := &packv0.Call{Session: b}
	if arg != nil {
		if call.Json, err = json.Marshal(arg); err != nil {
			return err
		}
	}
	return f(call)
}

func decode[T any](r *packv0.JSON, err error) (T, error) {
	var v T
	if err != nil {
		return v, err
	}
	if err := json.Unmarshal(r.GetJson(), &v); err != nil {
		return v, fmt.Errorf("pack: the plugin's reply: %w", err)
	}
	return v, nil
}

func (c *client) Info(ctx context.Context) (Info, error) {
	return decode[Info](c.c.Info(ctx, &packv0.Empty{}))
}

func (c *client) Install(ctx context.Context, s cluster.Session, r Request) (st Status, err error) {
	err = c.call(s, r, func(call *packv0.Call) error {
		st, err = decode[Status](c.c.Install(ctx, call))
		return err
	})
	return st, err
}

func (c *client) Status(ctx context.Context, s cluster.Session) (st Status, err error) {
	err = c.call(s, nil, func(call *packv0.Call) error {
		st, err = decode[Status](c.c.Status(ctx, call))
		return err
	})
	return st, err
}

func (c *client) Reset(ctx context.Context, s cluster.Session, services []string) error {
	return c.call(s, services, func(call *packv0.Call) error {
		_, err := c.c.Reset(ctx, call)
		return err
	})
}

func (c *client) Uninstall(ctx context.Context, s cluster.Session) error {
	return c.call(s, nil, func(call *packv0.Call) error {
		_, err := c.c.Uninstall(ctx, call)
		return err
	})
}

func (c *client) Access(ctx context.Context, s cluster.Session) (a Access, err error) {
	err = c.call(s, nil, func(call *packv0.Call) error {
		a, err = decode[Access](c.c.Access(ctx, call))
		return err
	})
	return a, err
}
