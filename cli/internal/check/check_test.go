// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package check

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

func TestAnInterruptedCheckLeavesNoToolRunningThatIgnoredSIGTERM(t *testing.T) {
	grace := termGrace
	termGrace = 200 * time.Millisecond
	t.Cleanup(func() { termGrace = grace })
	checks, state := t.TempDir(), t.TempDir()
	pidFile := filepath.Join(state, "pid")
	script := "check_stubborn() {\n  trap '' TERM\n  sleep 60 &\n  echo $! >" + pidFile + "\n  wait\n}\n"
	if err := os.WriteFile(filepath.Join(checks, "stubborn.sh"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(pidFile); err == nil {
				cancel()
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()

	_, err := Run(ctx, tool.Plain(t.TempDir()), release.GitHub{}, Options{Folders: []string{checks}, Only: []string{"stubborn"}})
	if err == nil {
		t.Error("an interrupted run passed")
	}

	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); alive(pid); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("the check's sleep, pid %d, outlived the run", pid)
		}
	}
}

// alive says whether pid is a process that has not exited; a zombie has.
func alive(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	stat, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return true
	}
	_, after, _ := strings.Cut(string(stat), ") ")
	return !strings.HasPrefix(after, "Z")
}
