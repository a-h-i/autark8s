// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package tooltest stands in for the mise of the machine a test runs on, and spares tests a tool's slow repeats.
package tooltest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// Env is the environment of the project at root.
func Env(t *testing.T, root string) tool.Env {
	t.Helper()
	env, err := tool.For(root)
	if err != nil {
		t.Fatal(err)
	}
	return env
}

// WriteProgram writes text to path as an executable, making its folder. No process is forked while the file is open for
// writing, so running it can't fail with "text file busy" (go.dev/issue/22315).
func WriteProgram(t testing.TB, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

// Stub puts first on PATH a tool called name with the shell script as its body.
func Stub(t *testing.T, name, script string) {
	t.Helper()
	dir := t.TempDir()
	WriteProgram(t, filepath.Join(dir, name), "#!/bin/sh\n"+script+"\n")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// Main runs a package's tests with the stand-ins first on PATH, and exits; a package's TestMain calls it.
func Main(m *testing.M) { os.Exit(Run(m)) }

// Run is Main for a TestMain with something of its own to clean up: it returns the exit code.
func Run(m *testing.M) int {
	remove, err := standIns()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer remove()
	return m.Run()
}

// talosctl is a script around the real talosctl, which takes half a second of CPU for new secrets: it keeps those it made
// for a Talos version, and later calls get the same ones. Calls that start before the first one ends make their own.
const talosctl = `#!/bin/sh
case "$*" in
"gen secrets --talos-version "*" -o -") made='%[2]s'/secrets-$4 ;;
*) exec '%[1]s' "$@" ;;
esac
if [ ! -e "$made" ]; then
	'%[1]s' "$@" >"$made.$$" || exit
	mv "$made.$$" "$made"
fi
exec cat "$made"
`

// realTalosctl is the talosctl on PATH. It can't be mise's shim, which would find the stand-in on PATH and start it again,
// without end.
func realTalosctl() (string, error) {
	const run = "run the tests with `mise x -- go test`"
	found, err := exec.LookPath("talosctl")
	if err != nil {
		return "", fmt.Errorf("%w: %s", err, run)
	}
	if file, err := filepath.EvalSymlinks(found); err != nil || strings.HasPrefix(filepath.Base(file), "mise") {
		return "", fmt.Errorf("%s is mise's shim, not talosctl itself: %s", found, run)
	}
	return found, nil
}

// standIns puts two scripts first on the process's PATH: talosctl, and a mise whose `env` gives the caller's PATH,
// trusting any mise.toml, and whose other commands are the real mise's. remove takes them away.
func standIns() (remove func(), err error) {
	talosctlPath, err := realTalosctl()
	if err != nil {
		return nil, err
	}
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
	scripts := map[string]string{"mise": script, "talosctl": fmt.Sprintf(talosctl, talosctlPath, bin)}
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			os.RemoveAll(bin)
			return nil, err
		}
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
