// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

const snapshotRules = "# etcd snapshots: all but a cluster's Secrets can be read in a plain one\n*.snap\n*.snap.zst.age\n"

func TestAnUpdatedGitignoreIsANewProjects(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.3.0", "a")
	want := read(t, root, ".gitignore")
	for name, was := range map[string]string{"LF": read(t, "testdata", "gitignore-v0.2.5"), "CRLF": toCRLF(read(t, "testdata", "gitignore-v0.2.5"))} {
		write(t, root, ".gitignore", was)
		changed, err := update.IgnoreSnapshots{}.Apply(update.Env{Root: root})
		if err != nil || !slices.Equal(changed, []string{".gitignore"}) {
			t.Errorf("%s: changed %v, %v", name, changed, err)
		}
		if got := read(t, root, ".gitignore"); got != want {
			t.Errorf("%s:\n%s\nwant:\n%s", name, got, want)
		}
	}
}

func TestIgnoreSnapshotsKeepsWhatAPersonWrote(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ was, want string }{
		"other rules":               {"mise.lock\n", "mise.lock\n\n" + snapshotRules},
		"no newline at the end":     {"mise.lock", "mise.lock\n\n" + snapshotRules},
		"one of the two rules":      {"*.snap\n", "*.snap\n\n" + snapshotRules},
		"both rules, their way":     {"*.snap.zst.age\n# ours\n*.snap\n", "*.snap.zst.age\n# ours\n*.snap\n"},
		"a rule that only mentions": {"# *.snap and *.snap.zst.age\n", "# *.snap and *.snap.zst.age\n\n" + snapshotRules},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			write(t, root, ".gitignore", c.was)
			changed, err := update.IgnoreSnapshots{}.Apply(update.Env{Root: root})
			if err != nil || (len(changed) == 1) != (c.was != c.want) {
				t.Errorf("changed %v, %v", changed, err)
			}
			if got := read(t, root, ".gitignore"); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}

func TestIgnoreSnapshotsMakesNoGitignore(t *testing.T) {
	t.Parallel()
	changed, err := update.IgnoreSnapshots{}.Apply(update.Env{Root: t.TempDir()})
	if err != nil || len(changed) != 0 {
		t.Errorf("changed %s, %v", strings.Join(changed, " "), err)
	}
}
