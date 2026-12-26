// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package atomicfile_test

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/atomicfile"
)

func TestTheOldFileStaysWholeUntilTheNewOneReplacesIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "versions.tf")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	old, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if err := atomicfile.Write(path, []byte("new"), 0o640); err != nil {
		t.Fatal(err)
	}
	if was, err := io.ReadAll(old); err != nil || string(was) != "old" {
		t.Errorf("the old file holds %q, %v", was, err)
	}
	if is, err := os.ReadFile(path); err != nil || string(is) != "new" {
		t.Errorf("the file holds %q, %v", is, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("%v, %v", info, err)
	}
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 1 {
		t.Errorf("the folder holds %v, %v", entries, err)
	}
}

func TestAWriteThatCannotReplaceLeavesNothingBehind(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "taken")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	err := atomicfile.Write(path, []byte("new"), 0o600)
	var failed *os.LinkError
	if !errors.As(err, &failed) || failed.Op != "rename" || failed.New != path {
		t.Fatalf("not a failed rename to %s: %v", path, err)
	}
	left, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 || left[0].Name() != "taken" {
		t.Errorf("left behind: %v", left)
	}
}
