// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package harness

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRefusalRequiresExitStatusAndReason(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	logs := t.TempDir()
	got := Runner{logs}.Run(ctx, Command{Args: []string{"sh", "-c", "echo progress; echo denied >&2; exit 1"}})
	if err := got.Expect(1, "denied"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		code       int
		text, want string
	}{
		{0, "", "exit 1, want 0"},
		{2, "denied", "exit 1, want 2"},
		{1, "unknown user", "missing expected reason: unknown user"},
		{1, "", "expected refusal needs a reason"},
	} {
		if err := got.Expect(tc.code, tc.text); err == nil || err.Error() != tc.want {
			t.Errorf("got %v, want %q", err, tc.want)
		}
	}
	for name, want := range map[string]string{"stdout": "progress\n", "stderr": "denied\n"} {
		b, err := os.ReadFile(filepath.Join(got.Log, name))
		if err != nil || string(b) != want {
			t.Errorf("private %s: got %q, %v, want %q", name, b, err, want)
		}
	}
}

func TestSensitiveOutputIsAvailableOnlyInMemory(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	got := Runner{t.TempDir()}.Run(ctx, Command{Args: []string{"sh", "-c", "cat; echo private >&2"}, Input: "secret", Sensitive: true})
	if got.Expect(0, "") != nil || got.Stdout != "secret" || got.Stderr != "private\n" {
		t.Fatalf("missing private output: %+v", got)
	}
	entries, err := os.ReadDir(got.Log)
	if err != nil || len(entries) != 1 || entries[0].Name() != "omitted" {
		t.Fatalf("want only omission marker, got %v, %v", entries, err)
	}
}

func TestMissingToolCannotBeARefusal(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	got := Runner{t.TempDir()}.Run(ctx, Command{Args: []string{"/absent-tool", "secret"}})
	if err := got.Expect(1, "absent"); err == nil || err.Error() != "command could not start: executable missing" {
		t.Fatalf("want safe launch failure, got %v", err)
	}
}

func TestDeadlineStopsGrandchildHoldingOutputOpen(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	got := Runner{t.TempDir()}.Run(ctx, Command{
		Args:      []string{"sh", "-c", `(trap '' TERM; exec sleep 4) & echo $!; wait`},
		Sensitive: true,
	})
	if !errors.Is(got.Err, context.DeadlineExceeded) || time.Since(start) > 3*time.Second || got.Stdout == "" {
		t.Fatalf("want deadline with inherited output closed promptly, got %+v after %v", got, time.Since(start))
	}
	// Linux can close the inherited pipe before the grandchild reaches zombie state.
	reaped, stop := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer stop()
	err := Wait(reaped, 10*time.Millisecond, func(context.Context) Answer {
		status, err := os.ReadFile("/proc/" + strings.TrimSpace(got.Stdout) + "/stat")
		if errors.Is(err, os.ErrNotExist) || strings.Contains(string(status), ") Z ") {
			return Yes()
		}
		if err != nil {
			return CouldNotAsk("cannot read grandchild state: " + err.Error())
		}
		return No("grandchild still alive")
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestStopAReadyChildAndDistinguishEarlyExit(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	r := Runner{t.TempDir()}
	child, err := r.Start(ctx, Command{Args: []string{"sh", "-c", "echo listening; exec sleep 10"}})
	if err != nil {
		t.Fatal(err)
	}
	defer child.Stop()
	if err := child.Ready(ctx, time.Millisecond, func(stdout string) Answer {
		if strings.Contains(stdout, "listening") {
			return Yes()
		}
		return No("waiting for listener")
	}); err != nil {
		t.Fatal(err)
	}
	if got := child.Stop(); got.Err != nil || got.Signal != syscall.SIGTERM {
		t.Fatalf("want deliberate SIGTERM, got %+v", got)
	}
	early, err := r.Start(ctx, Command{Args: []string{"true"}})
	if err != nil {
		t.Fatal(err)
	}
	early.Wait()
	if err := early.Ready(ctx, time.Millisecond, func(string) Answer { return Yes() }); err == nil || !strings.Contains(err.Error(), "command exited before ready") {
		t.Fatalf("exited child counted as ready: %v", err)
	}
}

func TestSensitiveChildCannotReportReadiness(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	child, err := (Runner{Logs: t.TempDir()}).Start(ctx, Command{Args: []string{"sleep", "10"}, Sensitive: true})
	if err != nil {
		t.Fatal(err)
	}
	defer child.Stop()
	if err := child.Ready(ctx, time.Millisecond, func(string) Answer { return Yes() }); err == nil || !strings.Contains(err.Error(), "sensitive") {
		t.Fatalf("want explicit rejection of sensitive child, got %v", err)
	}
}
