// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package auction

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestAnOpenerInTheForegroundIsLeftRunning(t *testing.T) {
	dir := t.TempDir()
	opener := filepath.Join(dir, "opener")
	script := "#!/bin/sh\ncd \"$1\"\necho $$ > pid.new\nmv pid.new pid\nwhile [ ! -e close ]; do sleep 0.02; done\ntouch closed\n"
	if err := os.WriteFile(opener, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	appears := func(name string) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("the opener wrote no %s file", name)
			}
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	if err := launch(ctx, 500*time.Millisecond, opener, dir); err != nil {
		t.Errorf("an opener that still runs is reported as a failure: %v", err)
	}
	cancel()
	appears("pid")
	pid, err := strconv.Atoi(strings.TrimSpace(string(read(t, filepath.Join(dir, "pid")))))
	if err != nil {
		t.Fatal(err)
	}
	if group, err := syscall.Getpgid(pid); err != nil || group == syscall.Getpgrp() {
		t.Errorf("group %d, %v: a Ctrl+C in the watcher's terminal reaches the opener", group, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "close"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	appears("closed")
}

func TestStoppingTheWatcherWhileItWaitsIsNoBrowserFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	var out, diagnostics bytes.Buffer
	r := New(&out, &diagnostics, nil)
	r.Open = func(ctx context.Context, _ string) error {
		cancel()
		return launch(ctx, time.Minute, "sleep", "1")
	}
	r.Play = func(context.Context, string, int) error {
		t.Error("played a sound after the stop")
		return nil
	}
	r.notify(ctx, []string{"one", "two"}, "hit", 5)
	if diagnostics.Len() != 0 {
		t.Errorf("reported %q", diagnostics.String())
	}
}

func TestPlayerFailure(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("CALLS", filepath.Join(dir, "calls"))
	if err := os.WriteFile(filepath.Join(dir, "player"), []byte("#!/bin/sh\necho play >> \"$CALLS\"\nexit 17\n"), 0700); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	r := New(&out, &diagnostics, nil)
	r.Play = func(ctx context.Context, kind string, n int) error { return playBatch(ctx, "player", kind, n) }
	r.notify(t.Context(), nil, "hit", 5)
	if got := string(read(t, os.Getenv("CALLS"))); got != strings.Repeat("play\n", 5) || strings.Count(diagnostics.String(), "could not play sound") != 1 {
		t.Fatalf("calls=%q errors=%q", got, diagnostics.String())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := playBatch(ctx, "player", "hit", 5); err != context.Canceled {
		t.Fatal(err)
	}
	if got := string(read(t, os.Getenv("CALLS"))); got != strings.Repeat("play\n", 5) {
		t.Fatal(got)
	}
}
