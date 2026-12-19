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

func dashboardStep(t *testing.T) update.DashboardFiles {
	t.Helper()
	for _, step := range update.Registered()["v0.2.0"].Steps {
		if dashboardStep, ok := step.(update.DashboardFiles); ok {
			return dashboardStep
		}
	}
	t.Fatal("v0.2.0 does not update dashboard files")
	return update.DashboardFiles{}
}

func applyDashboards(t *testing.T, root string) ([]string, error) {
	t.Helper()
	return dashboardStep(t).Apply(update.Env{Root: root, From: "v0.1.1", Version: "v0.2.0"})
}

func TestDashboardFilesAddsMissingFilesAndLeavesExistingFilesAlone(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "dashboards/hosts"), 0o755); err != nil {
		t.Fatal(err)
	}
	capacity := dashboardStep(t).Capacity.Theirs
	if err := os.WriteFile(filepath.Join(root, "dashboards/hosts/capacity.json"), []byte(capacity), 0o644); err != nil {
		t.Fatal(err)
	}
	projectDashboard := filepath.Join(root, "dashboards/project/custom.json")
	if err := os.MkdirAll(filepath.Dir(projectDashboard), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(projectDashboard, []byte("custom dashboard\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	files, err := applyDashboards(t, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0] != "dashboards/hosts/disk-io.json" {
		t.Errorf("changed files %v, want only the missing disk I/O dashboard", files)
	}
	for path, want := range map[string]string{
		"dashboards/hosts/capacity.json": capacity,
		"dashboards/project/custom.json": "custom dashboard\n",
	} {
		got, err := os.ReadFile(filepath.Join(root, path))
		if err != nil || string(got) != want {
			t.Errorf("%s is %q, %v; want preserved content %q", path, got, err, want)
		}
	}
	if got, err := os.ReadFile(filepath.Join(root, "dashboards/hosts/disk-io.json")); err != nil || len(got) == 0 {
		t.Errorf("disk I/O dashboard is absent: %v", err)
	}
}

func TestDashboardFilesMergesCapacityChangesAndKeepsAdopterEdits(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "dashboards/hosts/capacity.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	step := dashboardStep(t)
	base := step.Capacity.Bases["v0.1.1"]
	ours := strings.Replace(base, `"title": "Host capacity"`, `"title": "Adopter capacity"`, 1)
	if err := os.WriteFile(path, []byte(ours+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := applyDashboards(t, root); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "Adopter capacity") || !strings.Contains(string(got), "Host disk IO") {
		t.Error("capacity merge did not retain the title and release changes")
	}
}

func TestDashboardSnapshotAssetsMatchCanonicalDashboards(t *testing.T) {
	step := dashboardStep(t)
	for _, asset := range []struct{ path, content string }{
		{"hosts/capacity.json", step.Capacity.Theirs},
		{"hosts/disk-io.json", step.Adds[0].Content},
	} {
		canonical, err := os.ReadFile(filepath.Join("..", "..", "..", "dashboards", filepath.FromSlash(asset.path)))
		if err != nil {
			t.Fatal(err)
		}
		if string(canonical) != asset.content {
			t.Errorf("snapshot dashboard %s differs from canonical source", asset.path)
		}
	}
}

func TestDashboardFilesAlreadyAtTargetDoesNotNeedASourceRelease(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "dashboards/hosts/capacity.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	step := dashboardStep(t)
	if err := os.WriteFile(path, []byte(step.Capacity.Theirs), 0o644); err != nil {
		t.Fatal(err)
	}
	disk := filepath.Join(root, "dashboards/hosts/disk-io.json")
	if err := os.WriteFile(disk, []byte(step.Adds[0].Content), 0o644); err != nil {
		t.Fatal(err)
	}
	files, err := step.Apply(update.Env{Root: root, Version: "v0.2.0"})
	if err != nil || len(files) != 0 {
		t.Errorf("repeat update changed %v, %v", files, err)
	}
}
