// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

const (
	requirements = "ansible/requirements.yml"
	wroteAnew    = requirements + " was missing: wrote it anew from the starter\n"
)

// withoutRequirements returns a project that has committed the removal of its requirements file.
func withoutRequirements(t *testing.T) string {
	t.Helper()
	root := newProject(t, pinned, "a")
	git(t, root, "rm", "-q", requirements)
	git(t, root, "commit", "-q", "-m", "remove the requirements")
	return root
}

// startersRequirements is the file a new project of the release has.
func startersRequirements(t *testing.T, release string) string {
	t.Helper()
	root := t.TempDir()
	command(t, release, "init", root)
	return read(t, root, requirements)
}

func TestUpdateWritesAMissingRequirementsFileAsANewProjectOfTheTargetHasIt(t *testing.T) {
	t.Parallel()
	root := withoutRequirements(t)

	res, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3", "v0.1.0")})
	if err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}

	if got, want := read(t, root, requirements), startersRequirements(t, "v0.1.0"); got != want {
		t.Errorf("%s:\n%s\nwant:\n%s", requirements, got, want)
	}
	if n := strings.Count(res.out, wroteAnew); n != 1 {
		t.Errorf("the output says %d times that the file was written anew, want once:\n%s", n, res.out)
	}
	if status := git(t, root, "status", "--porcelain", "--", requirements); status != "" {
		t.Errorf("the file is not committed: %s", status)
	}
}

func TestAbortRemovesTheRequirementsFileTheUpdateWroteAnew(t *testing.T) {
	t.Parallel()
	root := withoutRequirements(t)
	opts := update.Options{Releases: releases(pinned, "v0.0.3"), Snapshots: stopsAt("v0.0.3", false)}
	if res, err := runUpdate(t, root, opts); !errors.Is(err, update.ErrStopped) {
		t.Fatalf("error %v, want the stop\n%s", err, res.out)
	}
	read(t, root, requirements)

	if res, err := runWith(t, root, opts, update.Abort); err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}

	if _, err := os.Lstat(filepath.Join(root, requirements)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s is still there after --abort: %v", requirements, err)
	}
}

func TestContinueWritesARequirementsFileRemovedDuringAStopAnew(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	opts := update.Options{Releases: releases(pinned, "v0.0.3"), Snapshots: stopsAt("v0.0.3", false)}
	if res, err := runUpdate(t, root, opts); !errors.Is(err, update.ErrStopped) {
		t.Fatalf("error %v, want the stop\n%s", err, res.out)
	}
	if err := os.Remove(filepath.Join(root, requirements)); err != nil {
		t.Fatal(err)
	}
	write(t, root, stopFile, "a: 1\n")

	res, err := runWith(t, root, opts, update.Continue)
	if err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}

	if got, want := git(t, root, "show", "HEAD:"+requirements)+"\n", startersRequirements(t, "v0.0.3"); got != want {
		t.Errorf("the commit's %s:\n%s\nwant:\n%s", requirements, got, want)
	}
	if !strings.Contains(res.out, wroteAnew) {
		t.Errorf("the output does not say the file was written anew:\n%s", res.out)
	}
}

func TestUpdateWritesNoRequirementsFileThroughALinkedFolder(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	outside := t.TempDir()
	git(t, root, "rm", "-q", "-r", "ansible")
	if err := os.Symlink(outside, filepath.Join(root, "ansible")); err != nil {
		t.Fatal(err)
	}
	git(t, root, "add", "ansible")
	git(t, root, "commit", "-q", "-m", "link the ansible folder")

	res, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3")})

	refusedRequirements(t, root, res, err, filepath.Join(root, "ansible")+" is a symlink: move it aside before retrying")
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Errorf("the update wrote outside the project: %v %v", entries, err)
	}
}

func TestUpdateWritesNoRequirementsFileThatGitIgnores(t *testing.T) {
	t.Parallel()
	root := withoutRequirements(t)
	write(t, root, ".gitignore", read(t, root, ".gitignore")+requirements+"\n")
	git(t, root, "commit", "-q", "-a", "-m", "ignore the requirements")

	res, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3")})

	refusedRequirements(t, root, res, err, requirements+" is ignored: remove the ignore rule before update --continue")
	if _, err := os.Lstat(filepath.Join(root, requirements)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the update wrote %s: %v", requirements, err)
	}
}

// refusedRequirements checks that the update failed for the reason, claimed no write, and can be aborted to a clean tree.
func refusedRequirements(t *testing.T, root string, res outcome, err error, reason string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), reason) {
		t.Fatalf("error %v, want %q\n%s", err, reason, res.out)
	}
	if strings.Contains(res.out, wroteAnew) || strings.Contains(res.out, "committed v") {
		t.Errorf("the output claims a write or a commit:\n%s", res.out)
	}
	if res, err := runWith(t, root, update.Options{Releases: releases(pinned, "v0.0.3")}, update.Abort); err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}
	if status := git(t, root, "status", "--porcelain"); status != "" {
		t.Errorf("--abort did not leave a clean tree:\n%s", status)
	}
}
