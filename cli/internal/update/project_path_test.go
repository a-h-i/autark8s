// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"os"
	"path/filepath"
	"testing"
)

// TestAProjectPathIsNotReadAsAPattern updates a project whose path, read as a pattern, matches a sibling project.
func TestAProjectPathIsNotReadAsAPattern(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, file, before, after string
		step                      Step
	}{
		{"cluster resolvers", "topology/clusters/web.yaml", "dns:\n  primary: 1.1.1.1\n", "dns:\n  resolvers:\n    primary: 1.1.1.1\n", ClusterResolvers{}},
		{"host setting", "topology/hosts/a.yaml", "lock_memory: true\n", "preallocate_memory: true\n", RenameHostSetting{From: "lock_memory", To: "preallocate_memory"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent := t.TempDir()
			ours, theirs := filepath.Join(parent, "project[1]"), filepath.Join(parent, "project1")
			writeProjectFile(t, ours, tc.file, tc.before)
			writeProjectFile(t, theirs, tc.file, tc.before)
			if _, err := tc.step.Apply(Env{Root: ours}); err != nil {
				t.Fatal(err)
			}
			for root, want := range map[string]string{ours: tc.after, theirs: tc.before} {
				got, err := os.ReadFile(filepath.Join(root, tc.file))
				if err != nil {
					t.Fatal(err)
				}
				if string(got) != want {
					t.Errorf("%s: got %q, want %q", filepath.Base(root), got, want)
				}
			}
		})
	}
}

func TestTofuPinsAreFoundInAProjectWhosePathIsAPattern(t *testing.T) {
	t.Parallel()
	const main = "tofu/clusters/web/main.tf"
	root := filepath.Join(t.TempDir(), "project[1]")
	writeProjectFile(t, root, main, "module \"cluster\" {\n  source = \"../../../platform/tofu/modules/cluster\"\n}\n")
	pins := &pinSet{root: root, files: map[string][]byte{}}
	if err := pins.scanTofu(); err != nil {
		t.Fatal(err)
	}
	if len(pins.pins) != 1 || pins.pins[0].file != main {
		t.Errorf("got %v", pins.pins)
	}
}

func writeProjectFile(t *testing.T, root, file, content string) {
	t.Helper()
	path := filepath.Join(root, file)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
