// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/localcloud-io/localcloud/internal/config"
)

// Record is what start remembers about a running cloud, so stop, status
// and logs find it where it was started, whatever the configuration says
// now.
//
// The fields are in the order the fieldalignment linter wants; its fixer
// drops doc comments when it reorders, so keep new fields in that order.
type Record struct {
	// Options are the pack options start installed with, which enable
	// and disable install with again, so nothing else changes.
	Options map[string]string `json:"options,omitempty"`
	// Plugins are the add-on plugins' version constraints start used, by
	// add-on name, so stop -v finds the same plugins.
	Plugins map[string]string `json:"plugins,omitempty"`
	// Pack is the pack's version constraint start used.
	Pack string `json:"pack,omitempty"`
	// EnginePool is the engines' port pool the kind cluster was made with
	// ("4510-4559:30510-30559"); "none" when it was made with none, empty
	// when localcloud did not make it and so cannot know.
	EnginePool string `json:"enginePool,omitempty"`
	// Addons are the add-ons start installed after the pack, in order.
	Addons []config.Addon `json:"addons,omitempty"`
	// Target is where the cloud runs.
	Target
	// CreatedCluster is whether localcloud made the kind cluster, so
	// stop deletes only a cluster localcloud made.
	CreatedCluster bool `json:"createdCluster,omitempty"`
}

// State is the running clouds, by name, in <state dir>/state.json.
type State struct {
	Clouds map[string]Record `json:"clouds"`
	// KeptAddons are add-ons localcloud installed on a cluster that
	// outlived the cloud that installed them (a stop without -v, or a
	// cluster another cloud still runs on), by Target.Key, so a later
	// start keeps them as localcloud's and a later stop -v removes them.
	KeptAddons map[string]Owned `json:"keptAddons,omitempty"`
	path       string
}

// Owned are add-ons localcloud installed, with their plugins' constraints.
type Owned struct {
	Plugins map[string]string `json:"plugins,omitempty"`
	Addons  []config.Addon    `json:"addons,omitempty"`
}

// Key names the target's cluster in KeptAddons.
func (t Target) Key() string { return t.Runtime + "/" + t.Cluster }

// Merge returns o with the add-ons of p it lacks appended, and their pins.
func (o Owned) Merge(p Owned) Owned {
	out := Owned{Addons: slices.Clone(o.Addons), Plugins: maps.Clone(o.Plugins)}
	for _, a := range p.Addons {
		if slices.ContainsFunc(out.Addons, func(b config.Addon) bool { return b.Name == a.Name }) {
			continue
		}
		out.Addons = append(out.Addons, a)
		if v, ok := p.Plugins[a.Name]; ok {
			if out.Plugins == nil {
				out.Plugins = map[string]string{}
			}
			out.Plugins[a.Name] = v
		}
	}
	return out
}

// OwnedOf is the add-ons r records as localcloud's.
func OwnedOf(r Record) Owned { return Owned{Addons: r.Addons, Plugins: r.Plugins} }

// Keep records add-ons left on t's cluster; none is a no-op.
func (st *State) Keep(t Target, o Owned) {
	if len(o.Addons) == 0 {
		return
	}
	if st.KeptAddons == nil {
		st.KeptAddons = map[string]Owned{}
	}
	st.KeptAddons[t.Key()] = st.KeptAddons[t.Key()].Merge(o)
}

// Take returns and forgets the add-ons kept on t's cluster.
func (st *State) Take(t Target) Owned {
	o := st.KeptAddons[t.Key()]
	delete(st.KeptAddons, t.Key())
	return o
}

// LoadState reads the state in dir; none is an empty State.
func LoadState(dir string) (*State, error) {
	st := &State{Clouds: map[string]Record{}, path: filepath.Join(dir, "state.json")}
	data, err := os.ReadFile(st.path)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, st); err != nil {
		return nil, fmt.Errorf("%s: %w", st.path, err)
	}
	if st.Clouds == nil {
		st.Clouds = map[string]Record{}
	}
	return st, nil
}

// Save writes the state.
func (st *State) Save() error {
	if err := os.MkdirAll(filepath.Dir(st.path), 0o750); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := st.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, st.path)
}

// Shares reports whether a cloud other than cloud runs on target t.
func (st *State) Shares(cloud string, t Target) bool {
	for name, r := range st.Clouds {
		if name != cloud && r.Runtime == t.Runtime && r.Cluster == t.Cluster {
			return true
		}
	}
	return false
}
