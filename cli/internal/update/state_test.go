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
)

func TestContinueRefusesAFileWithConflictMarkersOrYAMLThatDoesNotParse(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, file, content string
		why                 string // empty: the file is accepted
	}{
		{"a clean YAML file", "a.yaml", "a: 1\nb:\n  - c\n", ""},
		{"a clean YAML file of several documents", "a.yml", "a: 1\n---\nb: 2\n", ""},
		{"an empty YAML file", "a.yaml", "", ""},
		{"git's opening marker", "a.yaml", "a: 1\n<<<<<<< ours\nb: 2\n", "conflict markers"},
		{"git's separator", "a.txt", "x\n=======\ny\n", "conflict markers"},
		{"git's closing marker", "a.txt", "x\n>>>>>>> theirs\n", "conflict markers"},
		{"git's base marker", "a.txt", "x\n||||||| base\ny\n", "conflict markers"},
		{"a marker is a marker in any file", "script.sh", "<<<<<<< ours\n", "conflict markers"},
		{"markers in YAML are named as markers, not as a parse error", "a.yaml", "<<<<<<< ours\na: 1\n=======\na: 2\n>>>>>>> theirs\n", "conflict markers"},
		{"a marker not at the start of a line is text", "a.txt", "see <<<<<<< here\n  =======\n", ""},
		{"YAML that does not parse", "a.yaml", "a: [1\n", "not valid YAML"},
		{"YAML that does not parse, .yml", "a.yml", "a: 1\n\tb: 2\n", "not valid YAML"},
		{"a file that is not YAML is not parsed", "a.txt", "a: [1\n", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, c.file), []byte(c.content), 0o644); err != nil {
				t.Fatal(err)
			}
			got := unfixed(root, []string{c.file})
			if c.why == "" {
				if len(got) != 0 {
					t.Fatalf("refused: %v", got)
				}
				return
			}
			if len(got) != 1 || got[0].File != c.file || !strings.Contains(got[0].Why, c.why) {
				t.Fatalf("got %v, want %s refused for %q", got, c.file, c.why)
			}
		})
	}
}

func TestContinueIgnoresAFileThatIsGoneAndChecksOnlyTheNamedOnes(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "other.yaml"), []byte("a: [1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := unfixed(root, []string{"gone.yaml"}); len(got) != 0 {
		t.Errorf("refused %v", got)
	}
}

func TestSavingOverAStateFileThatCannotBeWrittenInPlaceStillReplacesIt(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := exec.Command("git", "-C", root, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "x").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if err := (&state{Branch: "old"}).save(root); err != nil {
		t.Fatal(err)
	}
	path, err := stateFile(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	if err := (&state{Branch: "new"}).save(root); err != nil {
		t.Fatal(err)
	}
	if got, err := loadState(root); err != nil || got == nil || got.Branch != "new" {
		t.Errorf("loaded %+v, %v", got, err)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 2 {
		t.Errorf("the state folder holds %d files, want state.json and target", len(entries))
	}
}

func TestAYAMLFileWithACapitalExtensionIsParsed(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "A.YAML"), []byte("a: [1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := unfixed(root, []string{"A.YAML"}); len(got) != 1 {
		t.Errorf("got %v", got)
	}
}

func TestTheStateIsWrittenBeforeTheTargetFile(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := exec.Command("git", "-C", root, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "x").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	path, err := stateFile(root)
	if err != nil {
		t.Fatal(err)
	}
	// A folder where the target file goes makes its write fail, so the save stops after whatever came first.
	if err := os.MkdirAll(filepath.Join(filepath.Dir(path), targetFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := (&state{Branch: "b", Target: "v1.0.0"}).save(root); err == nil {
		t.Fatal("the save did not fail")
	}
	if _, err := os.Stat(path); err != nil {
		t.Error("the target file was written before the state, so a reader can find a target without a state")
	}
}
