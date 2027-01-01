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
	t.Parallel()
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
	t.Parallel()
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

func TestAMergeThatHoldsADuplicateKeyIsAConflict(t *testing.T) {
	t.Parallel()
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

func TestAListWithANameRepeatedOnEachSideMerges(t *testing.T) {
	t.Parallel()
	base := "volumeMounts:\n  - name: data\n    mountPath: /a\n  - name: data\n    mountPath: /b\nreplicas: 1\nport: 80\nimage: x:1\n"
	ours := strings.Replace(base, "replicas: 1", "replicas: 2", 1)
	theirs := strings.Replace(base, "image: x:1", "image: x:2", 1)

	got, by, err := mergeFile("values.yaml", ours, base, theirs, "v0.0.2", "v0.1.0")

	if want := strings.Replace(ours, "image: x:1", "image: x:2", 1); err != nil || by != mergedByGit || got != want {
		t.Errorf("merged by rule %d (%v):\n%s\nwant:\n%s", by, err, got, want)
	}
}

func TestAReleasesChangeNeverGoesIntoTheAdoptersCopyOfAnItem(t *testing.T) {
	t.Parallel()
	item := "- a: X\n  c: 1\n  v: 1\n"
	alerts := strings.SplitAfterN(hostsAlloyRulesV001, "        - alert: ", 3)
	stopped := strings.TrimSuffix(alerts[1], "        - alert: ")
	reworded := edit(t, stopped, "# Logs and metrics leave through different writers, so this can fire while metrics flow.", "# Reworded.")
	ownAlert := "        - alert: " + edit(t, stopped, "AlloyLogsStopped", "Own")
	cases := []struct {
		name                     string
		ours, base, theirs, want string
	}{
		{
			name:   "an edited item with an exact copy after it",
			ours:   "- a: X\n  c: 9\n  v: 1\n- a: Own\n  c: 1\n  v: 1\n",
			base:   item,
			theirs: edit(t, item, "v: 1", "v: 2"),
			want:   "- a: X\n<<<<<<< ours\n  c: 9\n  v: 1\n- a: Own\n  c: 1\n  v: 1\n||||||| v0.2.0\n  c: 1\n  v: 1\n=======\n  c: 1\n  v: 2\n>>>>>>> v0.3.0\n",
		},
		{
			name:   "AlloyLogsStopped with its comment reworded and a copy after it",
			ours:   alerts[0] + reworded + ownAlert + "        - alert: " + alerts[2],
			base:   hostsAlloyRulesV001,
			theirs: hostsAlloyRulesV030,
		},
		{
			name:   "an item that starts as others do",
			ours:   "- op: add\n  path: /a\n  v: 1\n- op: replace\n  path: /own\n  v: 1\n- op: replace\n  path: /b\n  v: 5\n",
			base:   "- op: replace\n  path: /a\n  v: 1\n- op: replace\n  path: /b\n  v: 5\n",
			theirs: "- op: replace\n  path: /a\n  v: 2\n- op: replace\n  path: /b\n  v: 5\n",
		},
		{
			name:   "an item with its name on the second line",
			ours:   "- c: 1\n  a: X\n  d: 9\n  v: 1\n- c: 1\n  a: Own\n  d: 1\n  v: 1\n",
			base:   "- c: 1\n  a: X\n  d: 1\n  v: 1\n",
			theirs: "- c: 1\n  a: X\n  d: 1\n  v: 2\n",
		},
		{
			name:   "names that differ after a # in quotes",
			ours:   "- a: \"Disk #1\"\n  c: 9\n  v: 1\n- a: \"Disk #2\"\n  c: 1\n  v: 1\n",
			base:   "- a: \"Disk #1\"\n  c: 1\n  v: 1\n",
			theirs: "- a: \"Disk #1\"\n  c: 1\n  v: 2\n",
		},
		{
			name:   "an item with a comment at the start of a line",
			ours:   "- a: X\n  c: 9\n# note\n  v: 1\n- a: Own\n  c: 1\n# note\n  v: 1\n",
			base:   "- a: X\n  c: 1\n# note\n  v: 1\n",
			theirs: "- a: X\n  c: 1\n# note\n  v: 2\n",
		},
		{
			name:   "an entry of a map",
			ours:   "hosts:\n  a:\n    c: 9\n    v: 1\n  own:\n    c: 1\n    v: 1\n",
			base:   "hosts:\n  a:\n    c: 1\n    v: 1\n",
			theirs: "hosts:\n  a:\n    c: 1\n    v: 2\n",
		},
		{
			name:   "an entry of a map indented with tabs",
			ours:   "hosts:\n\ta:\n\t\tc: 9\n\t\tv: 1\n\town:\n\t\tc: 1\n\t\tv: 1\n",
			base:   "hosts:\n\ta:\n\t\tc: 1\n\t\tv: 1\n",
			theirs: "hosts:\n\ta:\n\t\tc: 1\n\t\tv: 2\n",
		},
		{
			name:   "an item in a list of an item",
			ours:   "- name: X\n  ports:\n    - port: 80\n      c: 9\n      v: 1\n- name: Own\n  ports:\n    - port: 80\n      c: 1\n      v: 1\n",
			base:   "- name: X\n  ports:\n    - port: 80\n      c: 1\n      v: 1\n",
			theirs: "- name: X\n  ports:\n    - port: 80\n      c: 1\n      v: 2\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := "alerts.yaml"
			if strings.Contains(c.ours, "\t") {
				path = "notes.txt"
			}
			got, by, err := mergeFile(path, c.ours, c.base, c.theirs, "v0.2.0", "v0.3.0")
			if err != nil {
				t.Fatal(err)
			}
			if by != mergedConflict {
				t.Errorf("merged by rule %d, want the conflict:\n%s", by, got)
			}
			if c.want != "" && got != c.want {
				t.Errorf("merged:\n%s\nwant:\n%s", got, c.want)
			}
			if strings.Contains(got, "\x01") {
				t.Errorf("the merge still has the lines' owners:\n%q", got)
			}
		})
	}
}

func TestAnEditOfALineAboveManyOthersLeavesThemToMerge(t *testing.T) {
	t.Parallel()
	for name, e := range map[string][]string{
		"a comment on the group":           {"- name: alloy\n", "- name: alloy # Ours.\n"},
		"a comment on the list":            {"rules:\n", "rules: # Ours.\n"},
		"a comment on the alert":           {"- alert: AlloyLogsStopped\n", "- alert: AlloyLogsStopped # Ours.\n"},
		"a comment at the start of a line": {"  groups:\n", "# Ours.\n  groups:\n"},
		"a comment above an alert":         {"        - alert: AlloyConfigNotLoaded\n", "        # Ours.\n        - alert: AlloyConfigNotLoaded\n"},
	} {
		t.Run(name, func(t *testing.T) {
			got, by, err := mergeFile("alerts.yaml", edit(t, hostsAlloyRulesV001, e...), hostsAlloyRulesV001, hostsAlloyRulesV030, "v0.2.0", "v0.3.0")
			if want := edit(t, hostsAlloyRulesV030, e...); err != nil || by != mergedByGit || got != want {
				t.Errorf("merged by rule %d (%v):\n%s\nwant:\n%s", by, err, got, want)
			}
		})
	}
	t.Run("a renamed group conflicts only near the change", func(t *testing.T) {
		got, by, err := mergeFile("alerts.yaml", edit(t, hostsAlloyRulesV001, "- name: alloy\n", "- name: mine\n"), hostsAlloyRulesV001, hostsAlloyRulesV030, "v0.2.0", "v0.3.0")
		if err != nil || by != mergedConflict {
			t.Fatalf("merged by rule %d (%v):\n%s", by, err, got)
		}
		before, conflict, _ := strings.Cut(got, "<<<<<<< ours\n")
		conflict, after, _ := strings.Cut(conflict, ">>>>>>> v0.3.0\n")
		if n := strings.Count(conflict, "\n"); n != 11 || !strings.HasSuffix(before, "annotations:\n") || !strings.HasSuffix(hostsAlloyRulesV030, after) {
			t.Errorf("the conflict has %d lines, want the 11 around the last change:\n%s", n, got)
		}
	})
}

func TestABlankLineAfterAnEditedItemKeepsItApartFromAnAddedOne(t *testing.T) {
	t.Parallel()
	base := "rules:\n  - a: X\n    v: 1\n\n  - a: Y\n    v: 1\n"
	ours := edit(t, base, "v: 1", "v: 9")
	added := []string{"\n  - a: Y\n", "\n  - a: New\n    v: 3\n\n  - a: Y\n"}

	got, by, err := mergeFile("alerts.yaml", ours, base, edit(t, base, added...), "v0.2.0", "v0.3.0")

	if want := edit(t, ours, added...); err != nil || by != mergedByGit || got != want {
		t.Errorf("merged by rule %d (%v):\n%s\nwant:\n%s", by, err, got, want)
	}
}

func TestACleanMergeKeepsEveryByteOfTheLines(t *testing.T) {
	t.Parallel()
	for name, base := range map[string]string{
		"block text, blank lines and a comment": "a:\n  - b: |\n      x  \n\n        # y\n\n  # Above.\n  - c: 1\n\n\nend: 1\nlast: 1\n",
		"tabs":                                  "a:\n\t- b\n\t\tc \n\t- d\n\t\te\nend: 1\nlast: 1\n",
		"CRLF":                                  "a:\r\n  - b: 1\r\n\r\n    c: 1\r\nend: 1\r\nlast: 1\r\n",
		"no indentation":                        "a\n\nb\nc\nend: 1\nlast: 1\n",
		"no newline at the end":                 "a:\n  - b: 1\n    c: 1\n  - d: 1\nend: 1\nlast: 1",
		"bytes of our own mark":                 "a:\n  - \x01b\n    \x010123456789abcdef\n  - d: 1\nend: 1\nlast: 1\n",
	} {
		t.Run(name, func(t *testing.T) {
			ours, theirs := "# Ours.\n"+base, edit(t, base, "last: 1", "last: 2")
			got, by, err := mergeFile("notes.txt", ours, base, theirs, "v0.2.0", "v0.3.0")
			if want := "# Ours.\n" + theirs; err != nil || by != mergedByGit || got != want {
				t.Errorf("merged by rule %d (%v):\n%q\nwant:\n%q", by, err, got, want)
			}
		})
	}
}

func TestOnlyAYAMLFileIsCheckedForDuplicates(t *testing.T) {
	t.Parallel()
	ours, base, theirs := "a\nk: 1\nb\nc\nd\n", "a\nb\nc\nd\n", "a\nb\nc\nd\nk: 2\n"

	got, by, err := mergeFile("notes.txt", ours, base, theirs, "v0.0.2", "v0.1.0")

	if err != nil || by != mergedByGit || got != "a\nk: 1\nb\nc\nd\nk: 2\n" {
		t.Errorf("merged by rule %d (%v):\n%s", by, err, got)
	}
}

func TestTheBaseIsTheNewestAtOrBeforeTheReleaseTheProjectComesFrom(t *testing.T) {
	t.Parallel()
	m := Merge{Path: "f.yaml", Bases: map[string]string{"v0.0.2": "two", "v0.0.4": "four", "v0.1.0-rc.1": "rc"}}
	for from, want := range map[string]string{"v0.0.2": "two", "v0.0.3": "two", "v0.0.4": "four", "v0.0.5": "four", "v0.1.0": "rc"} {
		if _, got, err := m.base(from, "v0.2.0"); err != nil || got != want {
			t.Errorf("from %s: base %q (%v), want %q", from, got, err, want)
		}
	}
	if _, _, err := m.base("v0.0.1", "v0.2.0"); err == nil || !strings.Contains(err.Error(), "no base for a project that comes from v0.0.1") {
		t.Errorf("from before every base: error %v", err)
	}
}

func TestFromACandidateOfTheTargetTheBaseIsTheFileTheCandidateMergedIn(t *testing.T) {
	t.Parallel()
	m := Merge{Path: "f.yaml", Theirs: "theirs", Bases: map[string]string{"v0.0.4": "four"}}
	for _, to := range []string{"v0.1.0-rc.2", "v0.1.0"} {
		if tag, got, err := m.base("v0.1.0-rc.1", to); err != nil || got != "theirs" || tag != "v0.1.0-rc.1" {
			t.Errorf("from v0.1.0-rc.1 to %s: base %q of %s (%v), want theirs of v0.1.0-rc.1", to, got, tag, err)
		}
	}
	if _, got, _ := m.base("v0.1.0-rc.1", "v0.2.0"); got != "four" {
		t.Errorf("from a candidate of another release: base %q, want four", got)
	}
	m.Bases["v0.1.0-rc.1"] = "rc.1"
	if _, got, _ := m.base("v0.1.0-rc.2", "v0.1.0"); got != "rc.1" {
		t.Errorf("from a later candidate when an earlier one shipped the file otherwise: base %q, want rc.1", got)
	}
}
