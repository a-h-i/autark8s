// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	_ "embed"
	"strings"
	"testing"
)

// mergeBase is an untyped HelmRelease whose values hold lists of maps keyed by name.
//
//go:embed testdata/merge-base.yaml
var mergeBase string

// edit returns content with each pair of old and new text replaced, failing when an old text is not there.
func edit(t *testing.T, content string, pairs ...string) string {
	t.Helper()
	for i := 0; i < len(pairs); i += 2 {
		if !strings.Contains(content, pairs[i]) {
			t.Fatalf("no %q to replace", pairs[i])
		}
		content = strings.Replace(content, pairs[i], pairs[i+1], 1)
	}
	return content
}

func TestMergeFileTakesTheFirstRuleThatSettlesTheFile(t *testing.T) {
	theirsImage := []string{"busybox:1.36", "busybox:1.37"}
	cases := []struct {
		name         string
		ours, theirs []string
		by           mergedBy
		want         []string
	}{
		{
			name:   "ours equal to theirs is left as it is",
			ours:   theirsImage,
			theirs: theirsImage,
			by:     mergedNothing,
			want:   theirsImage,
		},
		{
			name:   "ours equal to the base becomes theirs",
			theirs: theirsImage,
			by:     mergedTheirs,
			want:   theirsImage,
		},
		{
			name:   "an edit apart from the change merges through git with its comments",
			ours:   []string{"  interval: 1h\n", "  # Checked every half hour.\n  interval: 30m\n"},
			theirs: theirsImage,
			by:     mergedByGit,
			want:   []string{"  interval: 1h\n", "  # Checked every half hour.\n  interval: 30m\n", "busybox:1.36", "busybox:1.37"},
		},
		{
			name:   "an entry added on each side of a list keyed by name merges through kyaml",
			ours:   []string{"            name: alertmanager-configs\n", "            name: alertmanager-configs\n        # Our own volume.\n        - name: own\n          emptyDir: {}\n"},
			theirs: []string{"            name: alertmanager-configs\n", "            name: alertmanager-configs\n        - name: rendered\n          emptyDir:\n            medium: Memory\n"},
			by:     mergedByKyaml,
			want:   []string{"            name: alertmanager-configs\n", "            name: alertmanager-configs\n        # Our own volume.\n        - name: own\n          emptyDir: {}\n        - name: rendered\n          emptyDir:\n            medium: Memory\n"},
		},
		{
			name:   "an entry theirs added next to the adopter's edit of another merges through kyaml",
			ours:   []string{"busybox:1.36\n", "busybox:1.36\n          args: [--verbose]\n"},
			theirs: []string{"busybox:1.36\n", "busybox:1.36\n        - name: reloader\n          image: reloader:2.0\n"},
			by:     mergedByKyaml,
			want:   []string{"busybox:1.36\n", "busybox:1.36\n          args: [--verbose]\n        - name: reloader\n          image: reloader:2.0\n"},
		},
		{
			name:   "a key theirs removed next to the adopter's edit merges through kyaml",
			ours:   []string{"replicas: 1", "replicas: 2"},
			theirs: []string{"      fallbackConfig: default\n", ""},
			by:     mergedByKyaml,
			want:   []string{"replicas: 1", "replicas: 2", "      fallbackConfig: default\n", ""},
		},
		{
			name:   "a key the adopter added next to theirs' change merges through kyaml",
			ours:   []string{"      fallbackConfig: default\n", "      fallbackConfig: default\n      persistence:\n        enabled: true\n"},
			theirs: []string{"fallbackConfig: default", "fallbackConfig: tenants"},
			by:     mergedByKyaml,
			want:   []string{"      fallbackConfig: default\n", "      fallbackConfig: tenants\n      persistence:\n        enabled: true\n"},
		},
		{
			name:   "a key the adopter removed next to theirs' change merges through kyaml",
			ours:   []string{"      fallbackConfig: default\n", ""},
			theirs: []string{"replicas: 1", "replicas: 3"},
			by:     mergedByKyaml,
			want:   []string{"replicas: 1", "replicas: 3", "      fallbackConfig: default\n", ""},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ours := edit(t, mergeBase, c.ours...)
			got, by, err := mergeFile("values.yaml", ours, mergeBase, edit(t, mergeBase, c.theirs...), "v0.0.2", "v0.1.0")
			if err != nil {
				t.Fatal(err)
			}
			if by != c.by {
				t.Errorf("merged by rule %d, want %d", by, c.by)
			}
			if want := edit(t, mergeBase, c.want...); got != want {
				t.Errorf("merged:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

func TestMergeFileLeavesGitsConflictMarkersWhereNoRuleSettlesTheFile(t *testing.T) {
	cases := []struct {
		name         string
		ours, theirs []string
	}{
		{
			name:   "a key both sides changed to different values",
			ours:   []string{"replicas: 1", "replicas: 2"},
			theirs: []string{"replicas: 1", "replicas: 3"},
		},
		{
			name:   "an entry the adopter removed and theirs changed",
			ours:   []string{"        - name: renderer\n          image: busybox:1.36\n", ""},
			theirs: []string{"busybox:1.36", "busybox:1.37"},
		},
		{
			name:   "an entry theirs removed and the adopter changed",
			ours:   []string{"busybox:1.36", "busybox:1.36-ours"},
			theirs: []string{"        - name: renderer\n          image: busybox:1.36\n", ""},
		},
		{
			name:   "a file of more than one YAML document",
			ours:   []string{"replicas: 1", "replicas: 2", "            name: alertmanager-configs\n", "            name: alertmanager-configs\n---\nkind: ConfigMap\n"},
			theirs: []string{"      fallbackConfig: default\n", ""},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, by, err := mergeFile("values.yaml", edit(t, mergeBase, c.ours...), mergeBase, edit(t, mergeBase, c.theirs...), "v0.0.2", "v0.1.0")
			if err != nil {
				t.Fatal(err)
			}
			if by != mergedConflict {
				t.Errorf("merged by rule %d, want the conflict:\n%s", by, got)
			}
			for _, marker := range []string{"\n<<<<<<< ours\n", "\n||||||| v0.0.2\n", "\n=======\n", "\n>>>>>>> v0.1.0\n"} {
				if !strings.Contains(got, marker) {
					t.Errorf("no %q in:\n%s", marker, got)
				}
			}
		})
	}
}

func TestAMergeThatHoldsADuplicateKeyOrNameIsAConflict(t *testing.T) {
	keyedTwice := "list:\n  - name: a\n    v: 1\n  - name: a\n    v: 2\n"
	cases := []struct {
		name               string
		ours, base, theirs string
	}{
		{
			name:   "git merges a key each side added to a map with another value",
			ours:   edit(t, mergeBase, "      replicas: 1\n", "      replicas: 1\n      port: 1\n"),
			base:   mergeBase,
			theirs: edit(t, mergeBase, "            name: alertmanager-configs\n", "            name: alertmanager-configs\n      port: 2\n"),
		},
		{
			name:   "git merges an entry each side added to a list keyed by name with another value",
			ours:   edit(t, mergeBase, "      extraContainers:\n", "      extraContainers:\n        - name: sidecar\n          image: ours:1\n"),
			base:   mergeBase,
			theirs: edit(t, mergeBase, "          image: busybox:1.36\n", "          image: busybox:1.36\n        - name: sidecar\n          image: theirs:1\n"),
		},
		{
			name:   "kyaml merges a list whose entries share a name",
			ours:   strings.Replace(keyedTwice, "v: 2", "v: 9", 1),
			base:   keyedTwice,
			theirs: keyedTwice + "  - name: b\n    v: 3\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, by, err := mergeFile("values.yaml", c.ours, c.base, c.theirs, "v0.0.2", "v0.1.0")
			if err != nil {
				t.Fatal(err)
			}
			if by != mergedConflict {
				t.Errorf("merged by rule %d, want the conflict:\n%s", by, got)
			}
			for _, marker := range []string{"<<<<<<< ours\n", "\n||||||| v0.0.2\n", "\n=======\n", "\n>>>>>>> v0.1.0\n"} {
				if !strings.Contains(got, marker) {
					t.Errorf("no %q in:\n%s", marker, got)
				}
			}
		})
	}
}

func TestAKeyBothSidesAddedWithTheSameValueWhereGitWritesItTwiceMergesOnce(t *testing.T) {
	ours := edit(t, mergeBase, "      replicas: 1\n", "      replicas: 1\n      port: 1\n")
	theirs := edit(t, mergeBase, "            name: alertmanager-configs\n", "            name: alertmanager-configs\n      port: 1\n")

	got, by, err := mergeFile("values.yaml", ours, mergeBase, theirs, "v0.0.2", "v0.1.0")

	if err != nil || by != mergedByKyaml || got != ours {
		t.Errorf("merged by rule %d (%v):\n%s\nwant ours by kyaml", by, err, got)
	}
}

func TestOnlyAYAMLFileIsCheckedForDuplicates(t *testing.T) {
	ours, base, theirs := "a\nk: 1\nb\nc\nd\n", "a\nb\nc\nd\n", "a\nb\nc\nd\nk: 2\n"

	got, by, err := mergeFile("notes.txt", ours, base, theirs, "v0.0.2", "v0.1.0")

	if err != nil || by != mergedByGit || got != "a\nk: 1\nb\nc\nd\nk: 2\n" {
		t.Errorf("merged by rule %d (%v):\n%s", by, err, got)
	}
}

func TestTheBaseIsTheNewestAtOrBeforeTheReleaseTheProjectComesFrom(t *testing.T) {
	m := Merge{Path: "f.yaml", Bases: map[string]string{"v0.0.2": "two", "v0.0.4": "four", "v0.1.0-rc.1": "rc"}}
	for from, want := range map[string]string{"v0.0.2": "two", "v0.0.3": "two", "v0.0.4": "four", "v0.0.5": "four", "v0.1.0": "rc"} {
		if _, got, err := m.base(from); err != nil || got != want {
			t.Errorf("from %s: base %q (%v), want %q", from, got, err, want)
		}
	}
	if _, _, err := m.base("v0.0.1"); err == nil || !strings.Contains(err.Error(), "no base for a project that comes from v0.0.1") {
		t.Errorf("from before every base: error %v", err)
	}
}
