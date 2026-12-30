// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"path/filepath"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// talosFiles are the cluster's talos/<cluster>/patches/ folders, each kept by an empty .gitkeep: one for each
// place a machine config patch of the cluster can go.
func talosFiles(root string, c topology.Cluster) []FileText {
	folders := []string{"all", "controlplane", "worker", "nodes"}
	for _, pool := range c.Pools {
		folders = append(folders, filepath.Join("pools", pool))
	}
	var files []FileText
	for _, folder := range folders {
		files = append(files, FileText{filepath.Join(topology.TalosDir(root, c.Name), "patches", folder, ".gitkeep"), nil})
	}
	return files
}
