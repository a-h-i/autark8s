// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package tooltest stands in for the mise of the machine a test runs on.
package tooltest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Main runs a package's tests with the stand-in mise first on PATH, and exits; a package's TestMain calls it.
func Main(m *testing.M) { os.Exit(Run(m)) }

// Run is Main for a TestMain with something of its own to clean up: it returns the exit code.
func Run(m *testing.M) int {
	remove, err := mise()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer remove()
	return m.Run()
}

// mise puts first on the process's PATH a mise whose `env` gives the caller's PATH, trusting any mise.toml; its other
// commands are the real mise's. remove takes it away.
func mise() (remove func(), err error) {
	real, err := exec.LookPath("mise")
	if err != nil {
		real = "false"
	}
	bin, err := os.MkdirTemp("", "tooltest.")
	if err != nil {
		return nil, err
	}
	script := "#!/bin/sh\ncase \" $* \" in\n*\" env --json \"*) printf '{\"PATH\":\"%s\"}' \"$PATH\" ;;\n*) exec '" + real + "' \"$@\" ;;\nesac\n"
	path := os.Getenv("PATH")
	if err := os.WriteFile(filepath.Join(bin, "mise"), []byte(script), 0o755); err != nil {
		os.RemoveAll(bin)
		return nil, err
	}
	if err := os.Setenv("PATH", bin+string(os.PathListSeparator)+path); err != nil {
		os.RemoveAll(bin)
		return nil, err
	}
	return func() {
		os.Setenv("PATH", path)
		os.RemoveAll(bin)
	}, nil
}
