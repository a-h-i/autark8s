// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var binary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "autark8s-main.")
	if err != nil {
		panic(err)
	}
	binary = filepath.Join(dir, "autark8s")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		panic(string(out))
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func write(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

// run runs the built command on root with the stubs first on PATH, and returns its exit code and its stderr.
func run(t *testing.T, root string, stubs map[string]string, args ...string) (int, string) {
	t.Helper()
	tools := t.TempDir()
	write(t, filepath.Join(tools, "lib", "inventory"), "#!/bin/sh\n", 0o755)
	for name, script := range stubs {
		write(t, filepath.Join(tools, "bin", name), "#!/bin/sh\n"+script+"\n", 0o755)
	}
	cmd := exec.Command(binary, append(args, "--project", root)...)
	cmd.Env = append(os.Environ(), "PATH="+filepath.Join(tools, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	var stderr strings.Builder
	cmd.Stderr = &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return cmd.ProcessState.ExitCode(), stderr.String()
}

func project(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write(t, filepath.Join(root, "autark8s.yaml"), "{}\n", 0o644)
	write(t, filepath.Join(root, "topology", "hosts", "a.yaml"), "{}\n", 0o644)
	write(t, filepath.Join(root, "ansible", "inventory", "host_vars", "a.sops.yaml"), "{}\n", 0o644)
	return root
}

func TestAToolThatHadTheTerminalGivesItsExitCode(t *testing.T) {
	code, stderr := run(t, project(t), map[string]string{"ansible-playbook": "echo its own words >&2; exit 4"}, "host", "configure", "a")
	if code != 4 || stderr != "its own words\n" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

func TestAToolThatFailsInsideACommandIsNamed(t *testing.T) {
	code, stderr := run(t, project(t), map[string]string{"sops": "exit 3"}, "host", "passphrase", "a")
	if code != 1 || !strings.Contains(stderr, "sops: exit status 3") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}
