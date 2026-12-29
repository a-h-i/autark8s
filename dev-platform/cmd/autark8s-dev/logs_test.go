// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"bytes"
	"context"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

func TestLogsOfStoppedServer(t *testing.T) {
	dir := t.TempDir()
	fakeEngine(t, answer(protocol.Server{ID: "srv-7f3a", Files: dir, VM: protocol.VMStopped}))
	path := filepath.Join(dir, "console.log")
	if err := os.WriteFile(path, []byte("old\n"+strings.Repeat("line\r\n", 99)+"boot\x1b]52;c;abc\a\u009b☺"), 0600); err != nil {
		t.Fatal(err)
	}
	status, out, stderr := cli("server", "logs", "srv-7f3a")
	if status != 0 || stderr != "" || out != strings.Repeat("line\n", 99)+"boot]52;c;abc☺" {
		t.Fatalf("exit %d, output %q, error %q", status, out, stderr)
	}
}

func TestServerLogsSayHowToLogInToARunningServer(t *testing.T) {
	const hint = "This is the server's output, read-only. Log in with ssh root@198.51.100.21; journalctl there shows the system's own log.\n"
	for _, c := range []struct {
		name, console, stderr string
		server                protocol.Server
	}{
		{"after a whole line", "booted\n", hint, protocol.Server{VM: protocol.VMRunning}},
		{"after a prompt", "web login: ", "\n" + hint, protocol.Server{VM: protocol.VMRunning}},
		{"after no output", "", hint, protocol.Server{VM: protocol.VMRunning}},
		{"stopped", "web login: ", "", protocol.Server{VM: protocol.VMStopped}},
		{"starting", "booted\n", "", protocol.Server{VM: protocol.VMStarting}},
		{"being created", "booted\n", "", protocol.Server{VM: protocol.VMRunning, State: protocol.ServerCreating}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, protocol.ConsoleFile), []byte(c.console), 0600); err != nil {
				t.Fatal(err)
			}
			server := c.server
			server.ID, server.Files, server.Address = "srv-7f3a", dir, netip.MustParseAddr("198.51.100.21")
			fakeEngine(t, answer(server))
			status, out, stderr := cli("server", "logs", "srv-7f3a")
			if status != 0 || out != c.console || stderr != c.stderr {
				t.Fatalf("exit %d, output %q, error %q", status, out, stderr)
			}
		})
	}
}

func TestServiceLogs(t *testing.T) {
	for _, state := range []protocol.ServiceState{protocol.ServiceFailed, protocol.ServiceStopped} {
		t.Run(string(state), func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "journalctl"), []byte("#!/bin/sh\necho \"$@\"\nprintf 'failed\\033[0m\\n'\n"), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir)
			requests := fakeEngine(t, answer(protocol.Service{Unit: "example.service", State: state}))
			status, out, stderr := cli("service", "logs", "dns", "--namespace", "dev", "-f")
			if status != 0 || stderr != "" || out != "-f --user --user-unit=example.service --no-pager -n 100\nfailed[0m\n" {
				t.Fatalf("exit %d, output %q, error %q", status, out, stderr)
			}
			if len(*requests) != 1 || (*requests)[0].path != "/v1/namespaces/dev/services/dns" {
				t.Fatalf("requests %v", *requests)
			}
		})
	}
}

func TestServerLogsFollowAnUnfinishedLineUntilCancelled(t *testing.T) {
	dir := t.TempDir()
	fakeEngine(t, answer(protocol.Server{ID: "srv-7f3a", Files: dir, VM: protocol.VMRunning}))
	file, err := os.Create(filepath.Join(dir, "console.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString("boot"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	r, w := io.Pipe()
	defer r.Close()
	done := make(chan int, 1)
	var stderr bytes.Buffer
	go func() { done <- run(ctx, []string{"server", "logs", "srv-7f3a", "-f"}, w, &stderr); w.Close() }()
	for _, want := range []string{"boot", "login:"} {
		b := make([]byte, len(want))
		if _, err := io.ReadFull(r, b); err != nil {
			t.Fatalf("waiting for %q: %v, exit %d, stderr %q", want, err, <-done, stderr.String())
		} else if string(b) != want {
			t.Fatalf("got %q, error %v", b, err)
		}
		if want == "boot" {
			if _, err := file.WriteString("login:"); err != nil {
				t.Fatal(err)
			}
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("still following after cancellation")
	}
	if strings.Contains(stderr.String(), "ssh root@") {
		t.Fatalf("a login hint while following: %q", stderr.String())
	}
}

func TestFailedServerShowsTheUnitFailureBeforeTheOldConsole(t *testing.T) {
	dir := t.TempDir()
	fakeEngine(t, answer(protocol.Server{ID: "srv-7f3a", Files: dir, VM: protocol.VMFailed, Unit: "failed-vm.service"}))
	if err := os.WriteFile(filepath.Join(dir, "console.log"), []byte("previous boot"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "journalctl"), []byte("#!/bin/sh\ntest \"$2\" = --user-unit=failed-vm.service && echo 'cannot open drive'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	status, out, stderr := cli("server", "logs", "srv-7f3a")
	if status != 0 || stderr != "" || out != "Server srv-7f3a failed. Its journal follows.\ncannot open drive\nSerial console (may include earlier boots)\nprevious boot" {
		t.Fatalf("exit %d, output %q, error %q", status, out, stderr)
	}
}

func TestJournalRefusalKeepsTheReasonWithoutTerminalControls(t *testing.T) {
	dir := t.TempDir()
	fakeEngine(t, answer(protocol.Service{Unit: "dns.service"}))
	if err := os.WriteFile(filepath.Join(dir, "journalctl"), []byte("#!/bin/sh\nprintf 'denied\\033[0m\\n' >&2\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("AUTARK8S_DEV_NAMESPACE", "dev")
	status, out, stderr := cli("service", "logs", "dns")
	if status != 1 || out != "" || !strings.Contains(stderr, "denied[0m") {
		t.Fatalf("exit %d, output %q, error %q", status, out, stderr)
	}
}

func TestFailedServerStillShowsConsoleWhenJournalIsUnreadable(t *testing.T) {
	dir := t.TempDir()
	fakeEngine(t, answer(protocol.Server{ID: "srv-7f3a", Files: dir, VM: protocol.VMFailed, Unit: "failed-vm.service"}))
	if err := os.WriteFile(filepath.Join(dir, protocol.ConsoleFile), []byte("kernel panic"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "journalctl"), []byte("#!/bin/sh\necho 'permission denied' >&2\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	status, out, stderr := cli("server", "logs", "srv-7f3a")
	if status != 0 || !strings.Contains(stderr, "permission denied") || !strings.HasSuffix(out, "kernel panic") {
		t.Fatalf("exit %d, output %q, error %q", status, out, stderr)
	}
}
