// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package pack

import (
	"context"
	"fmt"

	"github.com/blairham/plugin-registry/launch"
)

// Serve is a pack binary's main: it serves p as cloud's pack and returns
// when the host is done with it.
func Serve(cloud string, p Pack) {
	launch.Serve(Family(cloud), Protocol, Dispense, &Plugin{Impl: p}, nil)
}

// Launched reports whether a host launched this process as cloud's pack, so
// a binary that is also a command line can choose which to be.
func Launched(cloud string) bool { return launch.Launched(Family(cloud)) }

// Dial launches the pack binary at path for cloud through m, with env added
// to its environment, and returns it as a Pack. m.Close, or Kill on the
// returned plugin, stops it.
func Dial(ctx context.Context, m *launch.Manager, cloud, path string, env ...string) (Pack, *launch.Plugin, error) {
	if err := ValidCloud(cloud); err != nil {
		return nil, nil, err
	}
	p, err := m.Launch(ctx, launch.Spec{
		Name:     Address("local", cloud),
		Path:     path,
		Dispense: Dispense,
		Family:   Family(cloud),
		Plugin:   &Plugin{},
		Env:      env,
	})
	if err != nil {
		return nil, nil, err
	}
	c, err := launch.As[*client](p)
	if err != nil {
		p.Kill()
		return nil, nil, fmt.Errorf("pack: %s: %w", path, err)
	}
	return c, p, nil
}
