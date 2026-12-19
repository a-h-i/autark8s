// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"bytes"
	"os"
	"path/filepath"
)

// DashboardFiles updates the platform dashboard paths owned by this release.
type DashboardFiles struct {
	Adds     []AddFile
	Capacity Merge
}

// Apply adds missing platform dashboards and merges the changed capacity dashboard.
func (d DashboardFiles) Apply(env Env) ([]string, error) {
	var changed []string
	for _, add := range d.Adds {
		files, err := add.Apply(env)
		changed = append(changed, files...)
		if err != nil {
			return changed, err
		}
	}
	path := filepath.Join(env.Root, filepath.FromSlash(d.Capacity.Path))
	if current, err := os.ReadFile(path); err == nil && bytes.Equal(current, []byte(d.Capacity.Theirs)) {
		return changed, nil
	}
	files, err := d.Capacity.Apply(env)
	return append(changed, files...), err
}
