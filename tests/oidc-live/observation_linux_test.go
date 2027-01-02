// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/tests/harness"
)

func TestIssuerReplacementWaitsThroughOldAndAbsentContainer(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	script := `#!/bin/sh
n=$(cat "$0.count" 2>/dev/null || echo 0)
echo $((n+1)) > "$0.count"
case $n in
0) echo 42 ;;
1) exit 125 ;;
2) echo 0 ;;
*) echo 43 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "podman"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	p := proof{ctx: ctx, runner: harness.Runner{Logs: dir}}
	if err := p.waitForReplacement("42"); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "podman.count")); err != nil || string(raw) != "4\n" {
		t.Fatalf("want fourth inspection with a new PID, got %q, %v", raw, err)
	}
}

func TestProcessThatExitedDuringReadIsSkipped(t *testing.T) {
	for _, errno := range []syscall.Errno{syscall.ESRCH, syscall.ENOENT, syscall.EACCES, syscall.EIO} {
		err := &os.PathError{Op: "read", Path: "/proc/42/cmdline", Err: errno}
		if unavailableProcess(err) != (errno != syscall.EIO) {
			t.Errorf("unexpected treatment of %v", err)
		}
	}
}

func TestPlainHTTPRequiresEvidenceOfRejection(t *testing.T) {
	for _, tc := range []struct {
		code    int
		message string
		refused bool
	}{
		{1, "Received HTTP/0.9 when not allowed", true},
		{52, "Empty reply from server", true},
		{1, "unknown flag", false},
		{7, "connection refused", false},
		{0, "", false},
	} {
		if plainHTTPRefused(harness.Result{Log: "example", Status: tc.code, Stderr: tc.message}) != tc.refused {
			t.Errorf("exit %d with %q", tc.code, tc.message)
		}
	}
}
