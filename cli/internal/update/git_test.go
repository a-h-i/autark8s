// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update/updatetest"
)

// repoOf is a git repository on the branch work with the files committed.
func repoOf(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for file, content := range files {
		updatetest.Write(t, root, file, content)
	}
	inGit(t, root, "init", "-q", "-b", "work")
	inGit(t, root, "config", "user.name", "t")
	inGit(t, root, "config", "user.email", "t@example.com")
	inGit(t, root, "add", "-A", "-f")
	inGit(t, root, "commit", "-q", "--allow-empty", "-m", "start")
	return root
}

func inGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestOnlyChangesInTheWayOfAnUpdateAreFound(t *testing.T) {
	t.Parallel()
	root := repoOf(t, map[string]string{"mise.toml": "a\n", "notes.txt": "a\n", ".gitignore": "ignored\n"})
	if changes, err := trackedChanges(root); err != nil || len(changes) > 0 {
		t.Errorf("a clean project has changes %v, %v", changes, err)
	}
	for _, file := range []string{"mise.toml", "kubernetes/ci/own.yaml", "kubernetes/ci/other.yaml", "topology/ignored", "kubernetes.md", "notes/kubernetes/a", "AGENTS.md", "tofu/ä b.tf"} {
		updatetest.Write(t, root, file, "b\n")
	}
	if changes, err := trackedChanges(root); err != nil || len(changes) != 1 || !strings.HasSuffix(changes[0], " mise.toml") {
		t.Errorf("the tracked changes are %q, %v", changes, err)
	}
	got, err := untrackedInReach(root)
	if want := []string{"AGENTS.md", "kubernetes/", "tofu/"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("the untracked files in reach are %q, %v, want %q", got, err, want)
	}
}

func TestTheFilesWithCRLFAreTheTrackedOnes(t *testing.T) {
	t.Parallel()
	root := repoOf(t, map[string]string{"crlf.yaml": "a\r\nb\r\n", "mixed file.yaml": "a\r\nb\n", "lf.yaml": "a\n"})
	updatetest.Write(t, root, "untracked.yaml", "a\r\n")
	got, err := filesWithCRLF(root)
	if want := []string{"crlf.yaml", "mixed file.yaml"}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %q, %v, want %q", got, err, want)
	}
	updatetest.Write(t, root, "mixed file.yaml", "a\nb\n")
	var out strings.Builder
	Options{Root: root, Out: &out}.sayLF(got, []string{"mixed file.yaml", "crlf.yaml", "lf.yaml"})
	if want := "wrote mixed file.yaml with LF line ends: it had CRLF\n"; out.String() != want {
		t.Errorf("printed %q, want %q", out.String(), want)
	}
}

func TestTheUpdatesBranchIsNewAndItsStartIsKept(t *testing.T) {
	t.Parallel()
	root := repoOf(t, nil)
	head := inGit(t, root, "rev-parse", "HEAD")
	start, detached, branch, err := startBranch(root)
	if err != nil || start != "work" || detached || branch != "deps/autark8s" || inGit(t, root, "symbolic-ref", "--short", "HEAD") != branch {
		t.Errorf("from a branch: %s, %v, %s, %v", start, detached, branch, err)
	}
	inGit(t, root, "branch", "deps/autark8s-1")
	inGit(t, root, "checkout", "-q", "--detach")
	start, detached, branch, err = startBranch(root)
	if err != nil || start != head || !detached || branch != "deps/autark8s-2" {
		t.Errorf("from a commit: %s, %v, %s, %v, want %s and deps/autark8s-2", start, detached, branch, err, head)
	}
}

func TestACommitOfAVersionHoldsItsFilesAlone(t *testing.T) {
	t.Parallel()
	root := repoOf(t, map[string]string{"changed": "a\n", "removed": "a\n", "other": "a\n", ".gitignore": "ignored\n"})
	for _, file := range []string{"changed", "other", "new", "ignored", "new[1]", "new1", "folder/mine"} {
		updatetest.Write(t, root, file, "b\n")
	}
	if err := os.Remove(filepath.Join(root, "removed")); err != nil {
		t.Fatal(err)
	}
	if err := commit(root, "one", []string{"changed", "removed", "new", "ignored", "new[1]", "folder", "never made"}); err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Fields(inGit(t, root, "-c", "core.quotePath=false", "show", "--name-only", "--format=%s")), []string{"one", "changed", "new", "new[1]", "removed"}; !slices.Equal(got, want) {
		t.Errorf("the commit holds %q, want %q", got, want)
	}
	if err := commit(root, "two", []string{"ignored", "never made"}); err == nil || err.Error() != `nothing to commit for "two"` {
		t.Errorf("a version without a file: %v", err)
	}
	if err := commitAll(root, "three", []string{"new1"}); err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Fields(inGit(t, root, "show", "--name-only", "--format=%s")), []string{"three", "new1", "other"}; !slices.Equal(got, want) {
		t.Errorf("the commit with every tracked change holds %q, want %q", got, want)
	}
	if err := commitAll(root, "four", nil); err == nil || err.Error() != `nothing to commit for "four"` {
		t.Errorf("a clean project: %v", err)
	}
}

func TestACommitThatFailsLeavesNothingStaged(t *testing.T) {
	t.Parallel()
	root := repoOf(t, map[string]string{"changed": "a\n"})
	inGit(t, root, "config", "commit.gpgSign", "true")
	inGit(t, root, "config", "gpg.program", "/nonexistent")
	updatetest.Write(t, root, "changed", "b\n")
	if err := commit(root, "one", []string{"changed"}); err == nil || !strings.HasPrefix(err.Error(), "git commit ") {
		t.Errorf("the commit that cannot be signed: %v", err)
	}
	if staged := inGit(t, root, "diff", "--cached", "--name-only"); staged != "" {
		t.Errorf("left staged: %s", staged)
	}
	if got := updatetest.Read(t, root, "changed"); got != "b\n" {
		t.Errorf("the change is gone: %q", got)
	}
}
