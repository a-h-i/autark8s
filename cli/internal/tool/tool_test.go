// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tool

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func script(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestToolsRunFromTheProjectsPathInItsFolder(t *testing.T) {
	root, ours, pinned := t.TempDir(), t.TempDir(), t.TempDir()
	script(t, ours, "mise", `echo '{"PATH":"`+pinned+":"+os.Getenv("PATH")+`"}'`)
	script(t, ours, "thing", "echo ours")
	script(t, pinned, "thing", "pwd -P; cat")
	t.Setenv("PATH", ours+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := os.WriteFile(filepath.Join(root, "mise.toml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := For(root).Output(context.Background(), []byte("input"), "thing")
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(root)
	if string(out) != real+"\ninput" {
		t.Errorf("got %q", out)
	}
}

func TestOutputsErrorHoldsWhatTheToolSaid(t *testing.T) {
	dir := t.TempDir()
	script(t, dir, "thing", "echo printed; echo why >&2; exit 2")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, err := For(t.TempDir()).Output(context.Background(), nil, "thing")
	if err == nil || err.Error() != "thing: why" || strings.Contains(err.Error(), "printed") {
		t.Errorf("got %v", err)
	}
}

func TestWithReplacesAVariable(t *testing.T) {
	t.Setenv("AUTARK8S_TEST", "old")
	e := For(t.TempDir())
	if got := e.With("AUTARK8S_TEST", "new"); got.Get("AUTARK8S_TEST") != "new" || e.Get("AUTARK8S_TEST") != "old" {
		t.Errorf("copy %q, original %q", got.Get("AUTARK8S_TEST"), e.Get("AUTARK8S_TEST"))
	}
}
