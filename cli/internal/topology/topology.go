// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// Package topology reads what a project's topology files say about a cluster.
package topology

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// HasDataDisks says whether the topology of the project at root gives a node of the cluster a data disk.
func HasDataDisks(root, cluster string) (bool, error) {
	path := filepath.Join(root, "topology", "clusters", cluster+".yaml")
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("the project has no cluster %s (%s)", cluster, path)
	} else if err != nil {
		return false, err
	}
	var file struct {
		NodePools map[string]struct {
			Nodes map[string]struct {
				DataDisks map[string]any `yaml:"data_disks"`
			} `yaml:"nodes"`
		} `yaml:"node_pools"`
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	for _, pool := range file.NodePools {
		for _, node := range pool.Nodes {
			if len(node.DataDisks) > 0 {
				return true, nil
			}
		}
	}
	return false, nil
}

// Clusters returns the names of the clusters the topology of the project at root has, sorted.
func Clusters(root string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(root, "topology", "clusters", "*.yaml"))
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(files))
	for _, file := range files {
		names = append(names, strings.TrimSuffix(filepath.Base(file), ".yaml"))
	}
	sort.Strings(names)
	return names, nil
}

// Pools returns the names of the node pools of the cluster, sorted.
func Pools(root, cluster string) ([]string, error) {
	path := filepath.Join(root, "topology", "clusters", cluster+".yaml")
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("the project has no cluster %s (%s)", cluster, path)
	} else if err != nil {
		return nil, err
	}
	var file struct {
		NodePools map[string]any `yaml:"node_pools"`
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	pools := make([]string, 0, len(file.NodePools))
	for pool := range file.NodePools {
		pools = append(pools, pool)
	}
	sort.Strings(pools)
	return pools, nil
}
