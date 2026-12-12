// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"path/filepath"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// AddClusterTalos writes talos/<cluster>/patches/ in the project at root: an empty folder for each
// place a machine config patch of the cluster can go. It returns the folders it made.
func AddClusterTalos(root, cluster string) ([]string, error) {
	c, err := topology.ReadCluster(root, cluster)
	if err != nil {
		return nil, err
	}
	folders := []string{"all", "controlplane", "worker", "nodes"}
	for _, pool := range c.Pools {
		folders = append(folders, filepath.Join("pools", pool))
	}
	var made []string
	for _, folder := range folders {
		dir := filepath.Join(root, "talos", cluster, "patches", folder)
		if err := writeNew(filepath.Join(dir, ".gitkeep"), nil); err != nil {
			return made, err
		}
		made = append(made, dir)
	}
	return made, nil
}
