// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestInitWritesTheProjectFileInANewFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	if err := Init(dir); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, File))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(settings) {
		t.Errorf("project file differs from the shipped one:\n%s", got)
	}
}

func TestInitKeepsAnExistingProjectFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, File)
	if err := os.WriteFile(path, []byte("mine: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Init(dir); !errors.Is(err, ErrExists) {
		t.Fatalf("got %v, want ErrExists", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "mine: true\n" {
		t.Errorf("the existing file was changed: %s", got)
	}
}

func TestInitLeavesOtherFilesAlone(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "README.md")
	if err := os.WriteFile(other, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Init(dir); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(other); string(got) != "hello\n" {
		t.Errorf("README.md was changed: %s", got)
	}
}

func TestRootFindsTheNearestProjectAbove(t *testing.T) {
	outer := t.TempDir()
	inner := filepath.Join(outer, "examples", "reference")
	deep := filepath.Join(inner, "topology", "hosts")
	for _, d := range []string{outer, inner} {
		if err := Init(d); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := Root(deep)
	if err != nil {
		t.Fatal(err)
	}
	if got != inner {
		t.Errorf("got %s, want %s", got, inner)
	}
}

func TestRootFailsOutsideAProject(t *testing.T) {
	if _, err := Root(t.TempDir()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}
