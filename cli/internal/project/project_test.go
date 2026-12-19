// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitWritesTheProjectFileAndEveryStarterFile(t *testing.T) {
	created, err := Init(t.TempDir(), Tools{Release: "v0.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{File}
	for _, f := range starterFiles {
		want = append(want, f.path)
	}
	if err := fs.WalkDir(starter, "starter/dashboards", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		want = append(want, strings.TrimPrefix(name, "starter/"))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want = append(want, ".git/")
	if strings.Join(created, " ") != strings.Join(want, " ") {
		t.Errorf("created %v, want %v", created, want)
	}
}

func TestInitKeepsAStarterFileAndARepositoryThatExist(t *testing.T) {
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "--quiet", dir).CombinedOutput(); err != nil {
		t.Skipf("git: %v: %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	created, err := Init(dir, Tools{Release: "v0.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(created, " "); strings.Contains(got, ".gitignore") || strings.Contains(got, ".git/") {
		t.Errorf("created %v", created)
	}
}

func TestInitStopsAtAnExistingProjectFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, File)
	if err := os.WriteFile(path, []byte("mine: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Init(dir, Tools{Release: "v0.1.0"}); !errors.Is(err, ErrExists) {
		t.Fatalf("got %v, want ErrExists", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "mine: true\n" {
		t.Errorf("the existing file was changed: %s", got)
	}
}

func TestRootFindsTheNearestProjectAbove(t *testing.T) {
	outer := t.TempDir()
	inner := filepath.Join(outer, "examples", "reference")
	deep := filepath.Join(inner, "topology", "hosts")
	for _, d := range []string{outer, inner} {
		if _, err := Init(d, Tools{Release: "v0.1.0"}); err != nil {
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

func TestToolsAreAReleaseOrAFolder(t *testing.T) {
	for value, want := range map[string]Tools{"v0.1.0": {Release: "v0.1.0"}, "v0.1.0-rc.2": {Release: "v0.1.0-rc.2"}, "../../autark8s-tools": {Folder: "../../autark8s-tools"}, "tools/": {Folder: "tools"}} {
		if got, err := ParseTools(value); err != nil || got != want {
			t.Errorf("%s: got %+v, %v", value, got, err)
		}
	}
	if _, err := ParseTools(""); err == nil {
		t.Error("no tools were accepted")
	}
}
