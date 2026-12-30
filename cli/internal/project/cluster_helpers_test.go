// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// The helpers below write one part of a cluster, without its secrets, for tests that need it on disk.

func writeFiles(files []FileText) ([]string, error) {
	var paths []string
	for _, f := range files {
		if err := writeNew(f.Path, f.Text); err != nil {
			return paths, err
		}
		paths = append(paths, f.Path)
	}
	return paths, nil
}

// addTopology writes the topology file of a cluster whose first host has the volume groups data and vms.
func addTopology(root string, c Cluster) (string, error) {
	names, err := topology.Clusters(root)
	if err != nil {
		return "", err
	}
	taken := map[int]string{}
	for _, name := range names {
		other, err := topology.ReadCluster(root, name)
		if err != nil {
			return "", err
		}
		taken[other.ID] = name
	}
	text, err := c.Text([]string{"data", "vms"}, taken)
	if err != nil {
		return "", err
	}
	path := topology.ClusterFile(root, c.Name)
	return path, writeNew(path, text)
}

func addTalos(root, cluster string) ([]string, error) {
	c, err := topology.ReadCluster(root, cluster)
	if err != nil {
		return nil, err
	}
	return writeFiles(talosFiles(root, c))
}

func addTofu(root string, t TofuRoot) ([]string, error) {
	files, err := t.rootFiles(root)
	if err != nil {
		return nil, err
	}
	return writeFiles(files)
}

func addKubernetes(root string, k KubernetesFolder) ([]string, error) {
	c, err := topology.ReadCluster(root, k.Cluster)
	if err != nil {
		return nil, err
	}
	k.ID = c.ID
	files, err := k.folderFiles(root)
	if err != nil {
		return nil, err
	}
	return writeFiles(files)
}

// tree lists every file under root but .git, with its content.
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			files[path] = "folder"
			return nil
		}
		raw, err := os.ReadFile(path)
		files[path] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}
