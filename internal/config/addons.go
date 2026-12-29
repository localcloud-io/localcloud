// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// Addon is one entry of a file's `addons:` list, in the shape of
// stack-spec's backends files: an add-on installed on the cluster through
// cluster-providers' runtime after the clouds' packs. Every add-on is the
// plugin cluster/addon/<name>, which the file's `plugins:` map pins.
type Addon struct {
	// Enabled is nil when the entry does not say; that means enabled. A
	// project file's enabled: false removes a user file's add-on.
	Enabled *bool `json:"enabled,omitempty"`
	// Name is the add-on's name, such as "eks".
	Name string `json:"name"`
	// Options are the add-on's own options, checked against the schema the
	// plugin reports.
	Options json.RawMessage `json:"options,omitempty"`
}

// IsEnabled reports whether the entry adds the add-on rather than removing
// it.
func (a Addon) IsEnabled() bool { return a.Enabled == nil || *a.Enabled }

// HasOptions reports whether the entry sets any option.
func (a Addon) HasOptions() bool {
	o := bytes.TrimSpace(a.Options)
	return len(o) > 0 && !bytes.Equal(o, []byte("null")) && !bytes.Equal(o, []byte("{}"))
}

// AddonType is the address type of the plugins add-ons are.
const AddonType = "cluster/addon"

// PluginNamespace is the one registry namespace localcloud takes plugins
// from.
const PluginNamespace = "localcloud-io"

// addonName is stack-spec's rule for an add-on's name.
var addonName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

// AddonAddress is the plugin address of the add-on called name.
func AddonAddress(name string) string { return PluginNamespace + "/" + AddonType + "/" + name }

// PluginAddon returns the add-on name of a `plugins:` key: an add-on
// plugin's address, with or without localcloud's namespace.
func PluginAddon(address string) (string, error) {
	rest := strings.TrimPrefix(address, PluginNamespace+"/")
	name, ok := strings.CutPrefix(rest, AddonType+"/")
	if !ok || !addonName.MatchString(name) {
		return "", fmt.Errorf("%q is not an add-on plugin's address, such as %s", address, AddonAddress("eks"))
	}
	return name, nil
}

// validateAddons reports a bad `addons:` list or `plugins:` map.
func validateAddons(addons []Addon, plugins map[string]string) []error {
	var errs []error
	seen := map[string]bool{}
	for i, a := range addons {
		p := fmt.Sprintf("addons[%d]", i)
		switch {
		case a.Name == "":
			errs = append(errs, fmt.Errorf("%s: an add-on needs a name", p))
		case !addonName.MatchString(a.Name):
			errs = append(errs, fmt.Errorf(
				"%s: %q is not a valid add-on name: letters, digits, '_', '.' and '-', starting with a letter or digit",
				p, a.Name,
			))
		case seen[a.Name]:
			errs = append(errs, fmt.Errorf("%s: add-on %q is listed twice", p, a.Name))
		}
		seen[a.Name] = true
		if !a.IsEnabled() && a.HasOptions() {
			errs = append(errs, fmt.Errorf("%s: options on a disabled add-on are never used", p))
		}
		if o := bytes.TrimSpace(a.Options); len(o) > 0 && o[0] != '{' && !bytes.Equal(o, []byte("null")) {
			errs = append(errs, fmt.Errorf("%s: options: a mapping of the add-on's options", p))
		}
	}
	for _, k := range slices.Sorted(maps.Keys(plugins)) {
		if _, err := PluginAddon(k); err != nil {
			errs = append(errs, fmt.Errorf("plugins: %w", err))
		}
		if strings.TrimSpace(plugins[k]) == "" {
			errs = append(errs, fmt.Errorf("plugins.%s: a version constraint, such as \">= 0.1, < 0.2\"", k))
		}
	}
	return errs
}

// Addons are the add-ons the files list, in order: the user file's, then
// the project file's, where an add-on the project lists again takes the
// project's options in place and one it disables is removed.
func (l *Loaded) Addons() []Addon {
	var out []Addon
	for _, f := range []*File{l.User, l.Project} {
		if f == nil {
			continue
		}
		for _, a := range f.Addons {
			i := slices.IndexFunc(out, func(b Addon) bool { return b.Name == a.Name })
			switch {
			case !a.IsEnabled() && i >= 0:
				out = slices.Delete(out, i, i+1)
			case !a.IsEnabled():
			case i >= 0:
				out[i] = Addon{Name: a.Name, Options: a.Options}
			default:
				out = append(out, Addon{Name: a.Name, Options: a.Options})
			}
		}
	}
	return out
}

// Plugins are the add-on plugins' version constraints the files pin, by
// add-on name: the project's over the user's.
func (l *Loaded) Plugins() map[string]string {
	out := map[string]string{}
	for _, f := range []*File{l.User, l.Project} {
		if f == nil {
			continue
		}
		for k, v := range f.Plugins {
			if name, err := PluginAddon(k); err == nil {
				out[name] = v
			}
		}
	}
	return out
}

// CheckAddons reports an add-on that no `plugins:` entry pins.
func CheckAddons(addons []Addon, plugins map[string]string) error {
	var errs []error
	for _, a := range addons {
		if _, ok := plugins[a.Name]; !ok {
			errs = append(errs, fmt.Errorf("add-on %q: pin its plugin under plugins, such as %s: \">= 0.1, < 0.2\"",
				a.Name, AddonAddress(a.Name)))
		}
	}
	return errors.Join(errs...)
}
