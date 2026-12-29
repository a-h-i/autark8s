// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestTheRootsAreTheFoldersWithAState(t *testing.T) {
	project := t.TempDir()
	for _, file := range []string{
		"tofu/dns/state.sops.yaml",
		"tofu/clusters/ci/state.sops.yaml",
		"tofu/net/edge_1/state.sops.yaml",
		"tofu/modules/disk/main.tf",
		"tofu/state.sops.yaml",
		"tofu/dns/.terraform/modules/x/state.sops.yaml",
		"tofu/.cache/state.sops.yaml",
	} {
		path := filepath.Join(project, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for root, target := range map[string]string{"dangling": "gone", "folder": "../dns", "linked": "../dns/state.sops.yaml"} {
		if err := os.Mkdir(filepath.Join(project, "tofu", root), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(project, "tofu", root, "state.sops.yaml")); err != nil {
			t.Fatal(err)
		}
	}
	roots, err := Roots(project)
	if want := []string{"clusters/ci", "dns", "linked", "net/edge_1"}; err != nil || !slices.Equal(roots, want) {
		t.Errorf("%q, %v, want %q", roots, err, want)
	}
	if roots, err := Roots(t.TempDir()); err == nil || len(roots) != 0 {
		t.Errorf("without a tofu folder: %q, %v", roots, err)
	}
}
