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
