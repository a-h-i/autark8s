// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/update/updatetest"
)

// says fails the test unless err is want, or none when want is empty; <root> in want stands for the project's folder.
func says(t *testing.T, name, root string, err error, want string) {
	t.Helper()
	want = strings.ReplaceAll(want, "<root>", root)
	if want == "" && err != nil || want != "" && (err == nil || err.Error() != want) {
		t.Errorf("%s: got %v, want %q", name, err, want)
	}
}

func link(t *testing.T, root, to, file string) {
	t.Helper()
	path := filepath.Join(root, file)
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.Symlink(to, path)); err != nil {
		t.Fatal(err)
	}
}

func TestALockFileIsReadOnlyThroughFoldersAndFilesOfTheProject(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		make func(root string)
		want string
	}{
		"the project's own": {func(root string) { updatetest.Write(t, root, ".mise/locks/a.lock", "x") }, ""},
		"a linked file":     {func(root string) { link(t, root, "/elsewhere", ".mise/locks/a.lock") }, "<root>/.mise/locks/a.lock is a symlink: move it aside before retrying"},
		"a linked folder":   {func(root string) { link(t, root, "/elsewhere", ".mise/locks") }, "<root>/.mise/locks is a symlink: move it aside before retrying"},
		"a folder":          {func(root string) { updatetest.Write(t, root, ".mise/locks/a.lock/b", "x") }, "<root>/.mise/locks/a.lock is not a regular file: move it aside before retrying"},
	} {
		root := t.TempDir()
		if raw, err := readLockFile(root, ".mise/locks/a.lock"); raw != nil || err != nil {
			t.Errorf("a missing file: %q, %v", raw, err)
		}
		c.make(root)
		raw, err := readLockFile(root, ".mise/locks/a.lock")
		says(t, name, root, err, c.want)
		if c.want == "" && string(raw) != "x" {
			t.Errorf("%s: read %q", name, raw)
		}
	}
}

// What git neither tracks nor shows is lost to --abort and to every clone.
func TestAFileIsWrittenOnlyWhereGitKeepsIt(t *testing.T) {
	t.Parallel()
	root := repoOf(t, map[string]string{".gitignore": "*.ignored\n", "tracked.ignored": ""})
	for name, c := range map[string]struct {
		file   string
		exists bool
		owned  []string
		want   string
	}{
		"tracked, though ignored":      {"tracked.ignored", true, nil, ""},
		"new":                          {"new", false, nil, ""},
		"untracked":                    {"new", true, nil, "new is untracked: move it outside the project before update --continue"},
		"untracked, of this update":    {"new", true, []string{"new"}, ""},
		"ignored":                      {"a.ignored", false, nil, "a.ignored is ignored: remove the ignore rule before update --continue, and commit that edit after the update"},
		"ignored and there":            {"a.ignored", true, nil, "a.ignored is ignored: move it outside the project and remove the ignore rule before update --continue, and commit that edit after the update"},
		"ignored, of this update":      {"a.ignored", true, []string{"a.ignored"}, "a.ignored is ignored: remove the ignore rule before update --continue, and commit that edit after the update"},
		"its name is a pattern of new": {"n*", true, nil, "n* is untracked: move it outside the project before update --continue"},
	} {
		says(t, name, root, checkOutput(root, c.file, c.exists, c.owned), c.want)
	}
}

func TestTheFilesMiseWouldPruneAreProtected(t *testing.T) {
	t.Parallel()
	const lock = ".mise/locks/npm/1/package-lock.json"
	for name, c := range map[string]struct {
		make  func(root string)
		owned []string
		want  string
	}{
		"no folder":        {func(string) {}, nil, ""},
		"no locks":         {func(root string) { updatetest.Write(t, root, ".mise/autark8s.toml", "") }, nil, ""},
		"tracked":          {func(root string) { updatetest.Write(t, root, lock, ""); inGit(t, root, "add", lock) }, nil, ""},
		"untracked":        {func(root string) { updatetest.Write(t, root, lock, "") }, nil, lock + " is untracked: move it outside the project before update --continue"},
		"of this update":   {func(root string) { updatetest.Write(t, root, lock, "") }, []string{lock}, ""},
		"a link":           {func(root string) { link(t, root, "/elsewhere", lock) }, nil, lock + " is not a regular file: move it aside before update --continue"},
		"a file for .mise": {func(root string) { updatetest.Write(t, root, ".mise", "") }, nil, "<root>/.mise must be a directory before update --continue"},
		"a link for .mise": {func(root string) { link(t, root, t.TempDir(), ".mise") }, nil, "<root>/.mise must be a directory before update --continue"},
	} {
		root := repoOf(t, nil)
		c.make(root)
		says(t, name, root, protectDependencies(root, c.owned), c.want)
	}
}

// misePass runs `mise lock` as a function: it writes the files.
func misePass(t *testing.T, files map[string]string, err error) Runner {
	return func(dir, name string, args ...string) error {
		if got := strings.Join(append([]string{name}, args...), " "); got != "mise lock" {
			t.Errorf("ran %s", got)
		}
		for file, content := range files {
			updatetest.Write(t, dir, file, content)
		}
		return err
	}
}

func TestTheToolsAreLockedAnewAndEveryLockIsTheVersions(t *testing.T) {
	t.Parallel()
	const old, made = ".mise/locks/npm/1/package-lock.json", ".mise/locks/npm/2/package-lock.json"
	root := repoOf(t, map[string]string{lockFile: "old\n", old: "{}\n"})
	st := &state{Pending: &pending{}}
	files, err := lockProject(Env{Root: root, Run: misePass(t, map[string]string{lockFile: "new\n", made: "{}\n"}, nil)}, st)
	if want := []string{lockFile, old, made}; err != nil || !slices.Equal(files, want) {
		t.Errorf("got %v, %v, want %v", files, err, want)
	}
	// The files mise may prune are recorded before it runs.
	saved, err := loadState(root)
	if want := []string{lockFile, old}; err != nil || !slices.Equal(saved.Pending.Changed, want) {
		t.Errorf("the state holds %+v, %v, want %v", saved, err, want)
	}
}

func TestARetriedLockStartsFromTheCommittedOne(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		files   map[string]string
		changed []string
		want    string // the lock file as mise finds it; empty for none
	}{
		"half written before":      {map[string]string{lockFile: "committed\n"}, []string{lockFile}, "committed\n"},
		"not of this update":       {map[string]string{lockFile: "committed\n"}, nil, "half\n"},
		"no lock file in the HEAD": {nil, []string{lockFile}, ""},
	} {
		root := repoOf(t, c.files)
		updatetest.Write(t, root, lockFile, "half\n")
		found := "never ran"
		run := func(dir, _ string, _ ...string) error {
			raw, err := os.ReadFile(filepath.Join(dir, lockFile))
			if err != nil && !os.IsNotExist(err) {
				return err
			}
			found = string(raw)
			updatetest.Write(t, dir, lockFile, "new\n")
			return nil
		}
		if _, err := lockProject(Env{Root: root, Run: run}, &state{Pending: &pending{Changed: c.changed}}); err != nil || found != c.want {
			t.Errorf("%s: mise found %q, %v, want %q", name, found, err, c.want)
		}
	}
}

func TestALockThatCannotBeKeptFailsTheVersion(t *testing.T) {
	t.Parallel()
	const hidden = ".mise/locks/npm/1/a.log"
	failed := errors.New("mise failed")
	for name, c := range map[string]struct {
		written map[string]string
		err     error
		want    string
	}{
		"mise fails":            {map[string]string{lockFile: "new\n"}, failed, "mise failed"},
		"an empty lock":         {map[string]string{lockFile: " \n"}, nil, "mise lock produced an empty mise.lock: check mise.toml before update --continue"},
		"no lock":               {nil, nil, "mise lock produced an empty mise.lock: check mise.toml before update --continue"},
		"a file git would hide": {map[string]string{lockFile: "new\n", hidden: ""}, nil, hidden + " is ignored: remove the ignore rule before update --continue, and commit that edit after the update"},
	} {
		root := repoOf(t, map[string]string{".gitignore": "*.log\n"})
		files, err := lockProject(Env{Root: root, Run: misePass(t, c.written, c.err)}, &state{Pending: &pending{}})
		says(t, name, root, err, c.want)
		if !slices.Equal(files, []string{lockFile}) {
			t.Errorf("%s: the files are %v", name, files)
		}
	}
}

func TestAStoppedLocksFilesAreTheUpdatesOwn(t *testing.T) {
	t.Parallel()
	const before, made = ".mise/locks/mine", ".mise/locks/npm/1/package-lock.json"
	root := repoOf(t, nil)
	updatetest.Write(t, root, before, "")
	updatetest.Write(t, root, made, "")
	p := &pending{Changed: []string{lockFile}, UntrackedBefore: []string{before}}
	if err := ownWrittenLocks(root, p); err != nil || !slices.Equal(p.Changed, []string{lockFile, made}) {
		t.Errorf("got %v, %v", p.Changed, err)
	}
	p = &pending{Changed: []string{"mise.toml"}}
	if err := ownWrittenLocks(root, p); err != nil || !slices.Equal(p.Changed, []string{"mise.toml"}) {
		t.Errorf("before the lock ran: %v, %v", p.Changed, err)
	}
	link(t, root, "/elsewhere", ".mise/locks/link")
	says(t, "a link", root, ownWrittenLocks(root, &pending{Changed: []string{lockFile}}), "<root>/.mise/locks/link is a symlink: move it aside before retrying")
}

func TestAMissingRequirementsFileComesBackFromTheStarterWhereGitKeepsIt(t *testing.T) {
	t.Parallel()
	starter, err := project.Requirements(project.Platform{Release: "v0.2.0"})
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		files map[string]string
		make  func(root string)
		text  string
		want  string
	}{
		"missing":         {nil, func(string) {}, string(starter), ""},
		"there":           {map[string]string{ansibleFile: "mine\n"}, func(string) {}, "mine\n", ""},
		"ignored":         {map[string]string{".gitignore": "ansible/\n"}, func(string) {}, "", ansibleFile + " is ignored: remove the ignore rule before update --continue, and commit that edit after the update"},
		"a linked folder": {nil, func(root string) { link(t, root, t.TempDir(), "ansible") }, "", "<root>/ansible is a symlink: move it aside before retrying"},
	} {
		root := repoOf(t, c.files)
		c.make(root)
		var out strings.Builder
		written, err := restoreRequirements(Env{Root: root, Version: "v0.2.0", Out: &out})
		says(t, name, root, err, c.want)
		wrote := c.text == string(starter)
		if slices.Equal(written, []string{ansibleFile}) != wrote || strings.HasPrefix(out.String(), ansibleFile+" was missing: ") != wrote {
			t.Errorf("%s: wrote %v and printed %q", name, written, out.String())
		}
		if text, err := os.ReadFile(filepath.Join(root, ansibleFile)); string(text) != c.text || (err != nil) != (c.text == "") {
			t.Errorf("%s: the file is %q, %v, want %q", name, text, err, c.text)
		}
	}
}
