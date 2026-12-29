// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// NoPool is the value of a pool setting that maps no pool.
const NoPool = "none"

// The node ports a pool may use: Kubernetes' default NodePort range, which
// a kind cluster serves.
const (
	minNodePort = 30000
	maxNodePort = 32767
	// maxPoolSize bounds a pool, so a typo in a range does not map tens of
	// thousands of ports.
	maxPoolSize = 1000
)

// PortRange is the ports First to Last, both included.
type PortRange struct {
	First, Last int
}

// Size is how many ports the range holds.
func (r PortRange) Size() int { return r.Last - r.First + 1 }

func (r PortRange) String() string { return fmt.Sprintf("%d-%d", r.First, r.Last) }

// ParseRange parses "A-B", ports 1 to 65535 with A no greater than B.
func ParseRange(v string) (PortRange, error) {
	a, b, ok := strings.Cut(strings.TrimSpace(v), "-")
	if !ok {
		return PortRange{}, fmt.Errorf("%q is not a port range, such as 4510-4559", v)
	}
	first, err := ParsePort(strings.TrimSpace(a))
	if err != nil {
		return PortRange{}, fmt.Errorf("port range %q: %w", v, err)
	}
	last, err := ParsePort(strings.TrimSpace(b))
	if err != nil {
		return PortRange{}, fmt.Errorf("port range %q: %w", v, err)
	}
	if first > last {
		return PortRange{}, fmt.Errorf("port range %q runs backwards", v)
	}
	return PortRange{First: first, Last: last}, nil
}

// Pool is a pool of host ports mapped one for one to node ports: host port
// Host.First+i is node port Node.First+i.
type Pool struct {
	Host, Node PortRange
}

func (p Pool) String() string { return p.Host.String() + ":" + p.Node.String() }

// ParsePool parses a host range and a node range into a pool: both
// NoPool is no pool (nil); otherwise both are ranges of the same size, at
// most 1000 ports, the node range inside 30000-32767.
func ParsePool(host, node string) (*Pool, error) {
	if host == NoPool && node == NoPool {
		return nil, nil //nolint:nilnil // no pool is not an error
	}
	if host == NoPool || node == NoPool {
		return nil, fmt.Errorf("engine ports: host %q and node %q: set both to %s, or neither", host, node, NoPool)
	}
	h, err := ParseRange(host)
	if err != nil {
		return nil, fmt.Errorf("engine host ports: %w", err)
	}
	n, err := ParseRange(node)
	if err != nil {
		return nil, fmt.Errorf("engine node ports: %w", err)
	}
	var errs []error
	if h.Size() != n.Size() {
		errs = append(errs, fmt.Errorf("engine ports: host %s holds %d ports and node %s holds %d: they map one for one",
			h, h.Size(), n, n.Size()))
	}
	if n.First < minNodePort || n.Last > maxNodePort {
		errs = append(errs, fmt.Errorf("engine node ports: %s is outside the node port range %d-%d", n, minNodePort,
			maxNodePort))
	}
	if h.Size() > maxPoolSize {
		errs = append(errs, fmt.Errorf("engine ports: %s holds %d ports; at most %d", h, h.Size(), maxPoolSize))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return &Pool{Host: h, Node: n}, nil
}

// validPoolValue reports a pool setting that is neither empty, NoPool nor
// a range.
func validPoolValue(v string) error {
	if v == "" || v == NoPool {
		return nil
	}
	_, err := ParseRange(v)
	return err
}

// parseBool parses a boolean setting.
func parseBool(v string) (bool, error) {
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	if err != nil {
		return false, fmt.Errorf("%q is not true or false", v)
	}
	return b, nil
}
