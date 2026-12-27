// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package kustomization

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var callers = Entry{List: "components", Value: "../c/callers", Comment: "Ours."}

// removed writes text as a kustomization, removes e from it and gives what is left.
func removed(t *testing.T, text string, e Entry) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "kustomization.yaml")
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Remove(file, e); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestRemoveTakesTheEntryWithItsCommentAndKeepsTheOthers(t *testing.T) {
	got := removed(t, "kind: Kustomization\ncomponents:\n  - ../own\n  # Ours.\n  - ../c/callers\n", callers)
	if want := "kind: Kustomization\ncomponents:\n  - ../own\n"; got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRemoveMatchesTheEntryAsAPath(t *testing.T) {
	got := removed(t, "kind: Kustomization\ncomponents:\n  - ../c/callers/\n  - ../own\n", callers)
	if want := "kind: Kustomization\ncomponents:\n  - ../own\n"; got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRemoveKeepsTheCommentsAroundTheLastEntryOfAList(t *testing.T) {
	got := removed(t, "kind: Kustomization\n# Our components.\ncomponents:\n  # Ours.\n  - ../c/callers\n  # - ../later\nresources:\n  - lgtm\n", callers)
	if strings.Contains(got, "components:") || strings.Contains(got, "Ours") {
		t.Errorf("the list stays:\n%s", got)
	}
	for _, c := range []string{"# Our components.", "# - ../later", "  - lgtm"} {
		if !strings.Contains(got, c) {
			t.Errorf("%q is gone:\n%s", c, got)
		}
	}
}

func TestRemoveKeepsTheCommentAfterAnEntryThatIsNotTheLast(t *testing.T) {
	got := removed(t, "kind: Kustomization\ncomponents:\n  - ../own\n  - ../c/callers\n  # - ../later\n", callers)
	if want := "kind: Kustomization\ncomponents:\n  - ../own\n  # - ../later\n"; got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRemoveKeepsTheCommentAboveAListThatEndsTheFile(t *testing.T) {
	got := removed(t, "kind: Kustomization\nresources:\n  - lgtm\n# Our components.\ncomponents:\n  - ../c/callers\n", callers)
	if strings.Contains(got, "components:") || !strings.Contains(got, "# Our components.") || !strings.Contains(got, "  - lgtm") {
		t.Errorf("got:\n%s", got)
	}
}

func TestRemoveOfAnEntryNotThereChangesNothing(t *testing.T) {
	text := "kind: Kustomization\nresources:\n- lgtm\n"
	if got := removed(t, text, callers); got != text {
		t.Errorf("got:\n%s", got)
	}
}

func TestReachesLooksInEveryFolderTheKustomizationTakesIn(t *testing.T) {
	const alloy = "autark8s/controllers/alloy"
	for name, c := range map[string]struct {
		files       map[string]string
		whole, part bool // what Reaches and ReachesInto say
	}{
		"itself":                     {map[string]string{".": "resources: [../../" + alloy + "/]\n"}, true, true},
		"a part of it":               {map[string]string{".": "components: [../../" + alloy + "/write/local]\n"}, false, true},
		"another part's name":        {map[string]string{".": "resources: [../../" + alloy + "-ours]\n"}, false, false},
		"the second folder":          {map[string]string{".": "resources: [a, b]\n", "a": "resources: []\n", "b": "resources: [../../../" + alloy + "]\n"}, true, true},
		"a component after resource": {map[string]string{".": "resources: [a]\ncomponents: [b]\n", "a": "resources: []\n", "b": "components: [../../../" + alloy + "]\n"}, true, true},
		"a folder's folder":          {map[string]string{".": "resources: [a]\n", "a": "resources: [b]\n", "a/b": "resources: [../../../../" + alloy + "]\n"}, true, true},
		"a folder that is skipped":   {map[string]string{".": "resources: [generated]\n", "generated": "resources: [../../../" + alloy + "]\n"}, false, false},
		"a folder that takes itself": {map[string]string{".": "resources: [a]\n", "a": "resources: [../a]\n"}, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			for folder, text := range c.files {
				if err := os.MkdirAll(filepath.Join(root, folder), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, folder, "kustomization.yaml"), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if got, err := Reaches(root, "controllers/alloy", "generated"); err != nil || got != c.whole {
				t.Errorf("Reaches: %v, %v", got, err)
			}
			if got, err := ReachesInto(root, "controllers/alloy", "generated"); err != nil || got != c.part {
				t.Errorf("ReachesInto: %v, %v", got, err)
			}
		})
	}
}
