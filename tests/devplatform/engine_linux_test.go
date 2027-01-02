// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package devplatform

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/tests/harness"
)

func TestEngineOwnsOneSocketUntilStoppedAndCanRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "engine-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "engine.sock")
	e := Engine{runner: harness.Runner{Logs: dir}, socket: socket, command: []string{"python3", "-c", `import socket, sys, time
s=socket.socket(socket.AF_UNIX)
s.bind(sys.argv[1])
print("started",file=sys.stderr)
time.sleep(10)`, socket}}
	defer e.Stop()
	for range 2 {
		if err := e.Keep(ctx); err != nil {
			t.Fatal(err)
		}
		if err := e.Keep(ctx); err != nil {
			t.Fatal(err)
		}
		if err := e.Stop(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(socket); !os.IsNotExist(err) {
			t.Fatalf("socket survived: %v", err)
		}
	}
	log, err := e.Log()
	if err != nil || strings.Count(log, "started") != 2 {
		t.Fatalf("want two engine starts, got %q, %v", log, err)
	}
}

func TestEngineCannotReplaceAnOrdinaryFile(t *testing.T) {
	dir := t.TempDir()
	socket := filepath.Join(dir, "engine.sock")
	if err := os.WriteFile(socket, []byte("mine"), 0600); err != nil {
		t.Fatal(err)
	}
	e := Engine{runner: harness.Runner{Logs: dir}, socket: socket}
	if err := e.Keep(t.Context()); err == nil || err.Error() != "engine socket path holds another file" {
		t.Fatalf("got %v, want refusal", err)
	}
	if data, _ := os.ReadFile(socket); string(data) != "mine" {
		t.Fatal("file lost")
	}
}

func TestUnreadyEngineIsStoppedBeforeRetry(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	dir := t.TempDir()
	socket := filepath.Join(dir, "engine.sock")
	e := Engine{runner: harness.Runner{Logs: dir}, socket: socket, command: []string{"sh", "-c", `touch "$1"; exec sleep 10`, "_", socket}}
	defer e.Stop()
	err := e.Keep(ctx)
	if err == nil || !strings.Contains(err.Error(), "cannot open engine socket") || !strings.Contains(err.Error(), "socket path holds another file") {
		t.Errorf("want readiness and cleanup errors, got %v", err)
	}
	if err := e.Keep(ctx); err == nil || err.Error() != "engine socket path holds another file" {
		t.Fatalf("retry reused unready engine: %v", err)
	}
}
