// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

// updatedWithOwnRules updates a project of v0.2.5, whose .gitignore has the adopter's lines around the release's, and returns its root
// and the .gitignore it had.
func updatedWithOwnRules(t *testing.T) (root, before string) {
	t.Helper()
	shipped, err := os.ReadFile(filepath.Join("..", "..", "internal", "update", "testdata", "gitignore-v0.2.5"))
	if err != nil {
		t.Fatal(err)
	}
	root = newProject(t, "v0.2.5", "a")
	before = "# Ours\n/scratch/\n" + string(shipped) + "\n# Ours too\n*.bak\n!keep.bak\n"
	commitFiles(t, root, map[string]string{".gitignore": before})
	res, err := runUpdate(t, root, update.Options{Releases: releases("v0.2.5", "v0.3.0"), Snapshots: update.Registered(), Apply: true})
	if err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}
	return root, before
}

func TestAnUpdatedProjectIgnoresEtcdSnapshots(t *testing.T) {
	t.Parallel()
	root, _ := updatedWithOwnRules(t)
	for name, file := range map[string]string{
		"encrypted":             "small-2026-12-30T12:15:00Z.snap.zst.age",
		"plain":                 "small-2026-12-30T12:15:00Z.snap",
		"encrypted in a folder": "talos/a/small-2026-12-30T12:15:00Z.snap.zst.age",
		"plain in a folder":     "talos/a/small-2026-12-30T12:15:00Z.snap",
	} {
		if out, err := exec.Command("git", "-C", root, "check-ignore", "--no-index", file).CombinedOutput(); err != nil {
			t.Errorf("%s: git does not ignore %s: %v %s", name, file, err, out)
		}
	}
}

func TestAnUpdateThatIgnoresEtcdSnapshotsKeepsTheAdoptersOwnRules(t *testing.T) {
	t.Parallel()
	root, before := updatedWithOwnRules(t)
	after := read(t, root, ".gitignore")
	if after == before {
		t.Error("the update did not change .gitignore")
	}
	rest := strings.Split(after, "\n")
	for _, line := range strings.Split(before, "\n") {
		for len(rest) > 0 && rest[0] != line {
			rest = rest[1:]
		}
		if len(rest) == 0 {
			t.Fatalf("the line %q is gone, or not where it was:\n%s", line, after)
		}
		rest = rest[1:]
	}
}
