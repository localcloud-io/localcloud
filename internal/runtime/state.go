// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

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
	path   string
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
