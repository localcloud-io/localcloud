// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package pack is the contract between localcloud and a cloud pack: the Go
// interface a pack implements, its plugin family and wire protocol (Serve on
// the pack's side, Dial on the host's), and, in package conformance, the
// suite every pack runs against itself.
//
// A pack runs one cloud's emulated services on a session the host brings up
// (a kind cluster, an existing cluster, or docker) and tells clients how to
// reach them. It is published as a registry plugin at cloud/<cloud>/pack.
//
// The contract is v0 until a second cloud's pack passes conformance: until
// then it may change in any release.
package pack

import (
	"context"
	"fmt"
	"regexp"

	"github.com/blairham/cluster-providers/cluster"
	"github.com/blairham/plugin-registry/family"
)

// Protocol is the wire protocol version this package speaks.
const Protocol = 1

// Dispense is the name the plugin serves its pack under.
const Dispense = "pack"

// CookieKey is the handshake cookie's environment variable; its value is
// the cloud's name.
const CookieKey = "LOCALCLOUD_PACK_PLUGIN"

var cloudName = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

// ValidCloud reports a cloud name a family cannot be made from: a cloud is
// lowercase letters, digits and single hyphens, starting with a letter.
func ValidCloud(cloud string) error {
	if !cloudName.MatchString(cloud) {
		return fmt.Errorf(
			"pack: cloud %q: a cloud is lowercase letters, digits and single hyphens, starting with a letter",
			cloud,
		)
	}
	return nil
}

// Family is the plugin family of cloud's packs. Every cloud has its own,
// derived here, so a new cloud needs no change to the registry or the host.
func Family(cloud string) family.Family {
	return family.Family{
		Name:      "cloud-pack-" + cloud,
		Type:      "cloud/" + cloud,
		Protocols: []int{Protocol},
		Cookie:    family.Cookie{Key: CookieKey, Value: cloud},
	}
}

// Address is the registry address of cloud's pack in namespace, without a
// registry or a version: <namespace>/cloud/<cloud>/pack.
func Address(namespace, cloud string) string {
	return namespace + "/cloud/" + cloud + "/pack"
}

// Pack is one cloud's pack. Every method that takes a session acts on that
// session alone; the host owns the session and closes it.
type Pack interface {
	// Info describes the pack. It needs no session and has no side effects.
	Info(ctx context.Context) (Info, error)

	// Install runs the services r names on s and returns once they are
	// ready. Installing again converges on r: services r no longer names
	// are removed. A service the pack does not offer is an error.
	Install(ctx context.Context, s cluster.Session, r Request) (Status, error)

	// Status reports the services installed on s; none is an empty Status,
	// not an error.
	Status(ctx context.Context, s cluster.Session) (Status, error)

	// Reset empties the named installed services' data, or every installed
	// service's when services is empty. A name that is not installed is an
	// error.
	Reset(ctx context.Context, s cluster.Session, services []string) error

	// Uninstall removes everything Install made on s. Uninstalling what is
	// not installed is not an error.
	Uninstall(ctx context.Context, s cluster.Session) error

	// Access is how a client reaches the installed services: the
	// environment a cloud SDK or CLI needs. Nothing installed is an error.
	Access(ctx context.Context, s cluster.Session) (Access, error)
}

// Info describes a pack.
type Info struct {
	// Cloud is the cloud the pack serves, as its family names it.
	Cloud string `json:"cloud"`
	// Name is the pack's own name, for people.
	Name string `json:"name"`
	// Version is the pack's release version.
	Version string `json:"version"`
	// Services are the services the pack can run.
	Services []Service `json:"services"`
}

// Service is one service a pack can run.
type Service struct {
	// Name is the service's name, as Request and Status use it.
	Name string `json:"name"`
	// Description says what it is, for people.
	Description string `json:"description,omitempty"`
	// Default is whether a Request that names no services runs it.
	Default bool `json:"default,omitempty"`
}

// Request is what to install.
type Request struct {
	// Services are the services to run; empty means every Default service.
	Services []string `json:"services,omitempty"`
	// Options are the pack's own settings, as the project file gives them.
	Options map[string]string `json:"options,omitempty"`
}

// Status is what is installed.
type Status struct {
	// Services are the installed services, in the order Info lists them.
	Services []ServiceStatus `json:"services,omitempty"`
}

// ServiceStatus is one installed service.
type ServiceStatus struct {
	// Name is the service's name.
	Name string `json:"name"`
	// Ready is whether it is serving.
	Ready bool `json:"ready"`
	// Endpoint is where a client on this machine reaches it, a URL.
	Endpoint string `json:"endpoint,omitempty"`
	// Message says why it is not ready, if it is not.
	Message string `json:"message,omitempty"`
}

// Access is how a client reaches a pack's services.
type Access struct {
	// Env is the environment a cloud SDK or CLI needs, such as an endpoint
	// URL, a region and fake credentials.
	Env map[string]string `json:"env"`
}

// Defaults are the names of info's Default services, in its order.
func (info Info) Defaults() []string {
	var names []string
	for _, s := range info.Services {
		if s.Default {
			names = append(names, s.Name)
		}
	}
	return names
}

// Offers reports whether the pack offers a service called name.
func (info Info) Offers(name string) bool {
	for _, s := range info.Services {
		if s.Name == name {
			return true
		}
	}
	return false
}

// Names are the names of the services st lists.
func (st Status) Names() []string {
	names := make([]string, 0, len(st.Services))
	for _, s := range st.Services {
		names = append(names, s.Name)
	}
	return names
}
