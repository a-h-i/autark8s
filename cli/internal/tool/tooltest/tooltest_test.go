// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tooltest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheTestsDoNotStartWithoutTheRealTalosctl(t *testing.T) {
	for name, want := range map[string]string{
		"mise's shim": "is mise's shim, not talosctl itself: run the tests with `mise x -- go test`",
		"none":        "executable file not found in $PATH: run the tests with `mise x -- go test`",
	} {
		t.Run(name, func(t *testing.T) {
			bin := t.TempDir()
			t.Setenv("PATH", bin)
			if name != "none" {
				mise := filepath.Join(t.TempDir(), "mise")
				WriteProgram(t, mise, "#!/bin/sh\nexit 1\n")
				if err := os.Symlink(mise, filepath.Join(bin, "talosctl")); err != nil {
					t.Fatal(err)
				}
			}
			remove, err := standIns()
			if err == nil {
				remove()
				t.Fatal("the tests start")
			}
			if !strings.Contains(err.Error(), want) {
				t.Errorf("got %v", err)
			}
		})
	}
}

func TestATestBinaryThatATestStartsHasTheStandInsToo(t *testing.T) {
	Stub(t, "talosctl", `echo real "$1"`)
	for _, which := range []string{"the test", "the test binary it starts"} {
		remove, err := standIns()
		if err != nil {
			t.Fatalf("%s: %v", which, err)
		}
		defer remove()
		if out, err := exec.Command("talosctl", "version").Output(); err != nil || string(out) != "real version\n" {
			t.Errorf("%s: %v, %q", which, err, out)
		}
	}
}
