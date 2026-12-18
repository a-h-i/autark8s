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
