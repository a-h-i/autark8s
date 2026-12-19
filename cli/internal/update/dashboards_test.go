// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

func dashboardSteps(t *testing.T) ([]update.AddFile, update.Merge) {
	t.Helper()
	var adds []update.AddFile
	var capacity update.Merge
	for _, step := range update.Registered()["v0.2.0"].Steps {
		switch step := step.(type) {
		case update.AddFile:
			if strings.HasPrefix(step.Path, "dashboards/") {
				adds = append(adds, step)
			}
		case update.Merge:
			if step.Path == "dashboards/hosts/capacity.json" {
				capacity = step
			}
		}
	}
	if len(adds) == 0 || capacity.Path == "" {
		t.Fatal("v0.2.0 does not contain dashboard additions and the capacity merge")
	}
	return adds, capacity
}

func applyDashboards(t *testing.T, root string) ([]string, error) {
	t.Helper()
	adds, capacity := dashboardSteps(t)
	var changed []string
	for _, add := range adds {
		files, err := add.Apply(update.Env{Root: root})
		changed = append(changed, files...)
		if err != nil {
			return changed, err
		}
	}
	files, err := capacity.Apply(update.Env{Root: root, From: "v0.1.1", Version: "v0.2.0"})
	return append(changed, files...), err
}

func TestDashboardFilesAddsFullTreeToProjectWithoutDashboards(t *testing.T) {
	root := t.TempDir()
	adds, _ := dashboardSteps(t)
	files, err := applyDashboards(t, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(adds) {
		t.Fatalf("changed %v, want all %d shipped dashboard files", files, len(adds))
	}
	for _, add := range adds {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(add.Path)))
		if err != nil || string(got) != add.Content {
			t.Errorf("%s is %q, %v; want snapshot content", add.Path, got, err)
		}
	}
	files, err = applyDashboards(t, root)
	if err != nil || len(files) != 0 {
		t.Errorf("repeat update changed %v, %v", files, err)
	}
}

func TestUnreleasedDashboardSnapshotMatchesCanonicalTree(t *testing.T) {
	released := filepath.Join("..", "..", "..", "docs", "releases", "v0.2.0")
	if _, err := os.Stat(released); err == nil {
		return
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	adds, _ := dashboardSteps(t)
	for _, add := range adds {
		canonical, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(add.Path)))
		if err != nil {
			t.Fatal(err)
		}
		if string(canonical) != add.Content {
			t.Errorf("unreleased snapshot %s differs from canonical source", add.Path)
		}
	}
}

func TestDashboardFilesMergesCapacityAndPreservesExistingDashboardFiles(t *testing.T) {
	root := t.TempDir()
	adds, capacity := dashboardSteps(t)
	base := capacity.Bases["v0.0.1"]
	ours := strings.Replace(base, `"title": "Host capacity"`, `"title": "Adopter capacity"`, 1)
	for path, content := range map[string]string{
		"dashboards/hosts/capacity.json": ours,
		"dashboards/ci/runners.json":     "edited dashboard\n",
		"dashboards/project/custom.json": "custom dashboard\n",
	} {
		fullPath := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := applyDashboards(t, root); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"dashboards/ci/runners.json":     "edited dashboard\n",
		"dashboards/project/custom.json": "custom dashboard\n",
	} {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil || string(got) != want {
			t.Errorf("%s is %q, %v; want preserved content %q", path, got, err, want)
		}
	}
	got, err := os.ReadFile(filepath.Join(root, "dashboards/hosts/capacity.json"))
	if err != nil || !strings.Contains(string(got), "Adopter capacity") || !strings.Contains(string(got), "Host disk IO") {
		t.Errorf("capacity merge is %q, %v; want adopter title and release changes", got, err)
	}
	for _, add := range adds {
		if add.Path == "dashboards/hosts/capacity.json" {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(add.Path))); err != nil {
			t.Errorf("missing shipped dashboard %s: %v", add.Path, err)
		}
	}
}
