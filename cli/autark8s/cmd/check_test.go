// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// checkFolder writes a folder of checks: each name maps to its script body.
func checkFolder(t *testing.T, checks map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range checks {
		script := "check_" + name + "() {\n" + body + "\n}\n"
		if err := os.WriteFile(filepath.Join(dir, name+".sh"), []byte(script), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestCheckEndsWithTheFailedChecksOutputAndTheSummary(t *testing.T) {
	folder := checkFolder(t, map[string]string{
		"alpha": "return 0",
		"beta":  "echo 'bad/file: trailing whitespace'; echo 'other/file: no final newline'; return 1",
		"gamma": "echo 'noise from a passing check'; return 0",
	})
	root := t.TempDir()
	out, err := run(t, "check", "--root", root, "--checks", folder, "--only", "alpha", "--only", "beta", "--only", "gamma")
	if err == nil {
		t.Fatal("a failing check must fail the command")
	}
	want := "beta:\n  bad/file: trailing whitespace\n  other/file: no final newline\n"
	if !strings.HasSuffix(out, want) {
		t.Errorf("the output must end with the failed check's name and output, got:\n%s", out)
	}
	if got := err.Error(); got != "1 of 3 checks failed: beta" {
		t.Errorf("summary = %q", got)
	}
}

func TestCheckPassingRunPrintsOnlyPass(t *testing.T) {
	folder := checkFolder(t, map[string]string{"alpha": "echo noise; return 0"})
	out, err := run(t, "check", "--root", t.TempDir(), "--checks", folder, "--only", "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if out != "PASS alpha\n" {
		t.Errorf("output = %q", out)
	}
}
