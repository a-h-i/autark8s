// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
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
	if status != 0 || stderr != "" || out != strings.Repeat("line\n", 99)+"boot☺" {
		t.Fatalf("exit %d, output %q, error %q", status, out, stderr)
	}
}

func TestServerLogsDropWholeTerminalSequences(t *testing.T) {
	for _, c := range []struct{ name, console, want string }{
		{"colours", "[\x1b[0;32m  OK  \x1b[0m] Started\r\n", "[  OK  ] Started\n"},
		{"cursor and mode", "\x1b[2J\x1b[?7l\x1b[1;1Ha\x1b7b\x1b8c\x1bcd\x1b(Be", "abcde"},
		{"titles and device strings", "a\x1b]0;title\ab\x1b]3008;start=x\x1b\\c\x1bP+q544e\x1b\\d\x1b_x\u009ce", "abcde"},
		{"one-rune forms", "a\u009b31mb\u009d0;title\u009cc\u0090q\ad", "abcd"},
		{"cancelled", "a\x1b[31\x18b\x1b]0;t\x1ac", "abc"},
		{"a control inside", "a\x1b[3\r1mb", "ab"},
		{"unfinished at the end of a line", "a\x1b]0;title\nb\x1b[31\nc\x1b\nd", "a\nb\nc\nd"},
		{"unfinished at the end of the output", "a\x1b[0;3", "a"},
		{"other text after an escape", "a\x1b[☺b\x1b\tc", "a☺b\tc"},
		{"broken by another", "a\x1b[3\x1b[31mb", "ab"},
		{"a kernel line after an escape", "\x1b[    1.194573] systemd[1]: up\n", "[    1.194573] systemd[1]: up\n"},
		{"a kernel line after an introducer", "\x1b[[    1.1] up\n", "[    1.1] up\n"},
		{"a kernel line among parameters", "\x1b[0;1;3[    1.1] up\n", "[    1.1] up\n"},
		{"the first of the 100 lines inside one", "\x1b]0;one\ntwo\a\n" + strings.Repeat("x\n", 99), "two\n" + strings.Repeat("x\n", 99)},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, protocol.ConsoleFile), []byte(c.console), 0600); err != nil {
				t.Fatal(err)
			}
			fakeEngine(t, answer(protocol.Server{ID: "srv-7f3a", Files: dir, VM: protocol.VMStopped}))
			status, out, stderr := cli("server", "logs", "srv-7f3a")
			if status != 0 || stderr != "" || out != c.want {
				t.Fatalf("exit %d, output %q, want %q, error %q", status, out, c.want, stderr)
			}
		})
	}
}

func TestServerLogsFollowASequenceCutBetweenReads(t *testing.T) {
	dir := t.TempDir()
	fakeEngine(t, answer(protocol.Server{ID: "srv-7f3a", Files: dir, VM: protocol.VMRunning}))
	file, err := os.Create(filepath.Join(dir, protocol.ConsoleFile))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	r, w := io.Pipe()
	defer r.Close()
	done := make(chan int, 1)
	var stderr bytes.Buffer
	go func() { done <- run(ctx, []string{"server", "logs", "srv-7f3a", "-f"}, w, &stderr); w.Close() }()
	// Each write is read before the next is made, so every one ends inside a sequence.
	for _, step := range []struct{ write, want string }{{"a\x1b[0;3", "a"}, {"2mb\x1b]0;ti", "b"}, {"tle\ac\x1b", "c"}, {"[1md", "d"}} {
		if _, err := file.WriteString(step.write); err != nil {
			t.Fatal(err)
		}
		b := make([]byte, len(step.want))
		if _, err := io.ReadFull(r, b); err != nil {
			t.Fatalf("waiting for %q: %v, exit %d, stderr %q", step.want, err, <-done, stderr.String())
		} else if string(b) != step.want {
			t.Fatalf("got %q, want %q", b, step.want)
		}
	}
	cancel()
	<-done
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
			for _, flag := range []string{"--namespace", "-n"} {
				*requests = nil
				status, out, stderr := cli("service", "logs", "dns", flag, "dev", "-f")
				if status != 0 || stderr != "" || out != "-f --user --no-pager -n 100 _SYSTEMD_USER_UNIT=example.service + USER_UNIT=example.service + COREDUMP_USER_UNIT=example.service"+
					" + OBJECT_SYSTEMD_USER_UNIT=example.service + SYSLOG_IDENTIFIER=example.service\nfailed\n" {
					t.Fatalf("%s: exit %d, output %q, error %q", flag, status, out, stderr)
				}
				if len(*requests) != 1 || (*requests)[0].path != "/v1/namespaces/dev/services/dns" {
					t.Fatalf("%s: requests %v", flag, *requests)
				}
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
	if err := os.WriteFile(filepath.Join(dir, "journalctl"), []byte("#!/bin/sh\ncase \"$*\" in *SYSLOG_IDENTIFIER=failed-vm.service*) echo 'cannot open drive' ;; esac\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	status, out, stderr := cli("server", "logs", "srv-7f3a")
	if status != 0 || stderr != "" || out != "Server srv-7f3a failed. Its journal follows.\ncannot open drive\nSerial console (may include earlier boots)\nprevious boot" {
		t.Fatalf("exit %d, output %q, error %q", status, out, stderr)
	}
}

func TestLogsShowAJournalLineThatLostItsUnitAndNoOthers(t *testing.T) {
	if exec.Command("systemctl", "--user", "show-environment").Run() != nil {
		t.Skip("no systemd user session")
	}
	run := time.Now().UnixNano()
	unit := fmt.Sprintf("autark8s-dev-test-lost-%d.service", run)
	other := fmt.Sprintf("autark8s-dev-test-other-%d.service", run)
	// Lines written from outside the unit, as the journal keeps one whose process ended before it was read.
	for _, line := range []struct{ identifier, message string }{{other, "the other's cause"}, {unit, "cannot open drive"}} {
		cmd := exec.Command("systemd-cat", "--identifier="+line.identifier)
		cmd.Stdin = strings.NewReader(line.message + "\n")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("systemd-cat: %v: %s", err, out)
		}
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, protocol.ConsoleFile), []byte("previous boot"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name   string
		answer any
		args   []string
	}{
		{"server", protocol.Server{ID: "srv-7f3a", Files: dir, VM: protocol.VMFailed, Unit: unit}, []string{"server", "logs", "srv-7f3a"}},
		{"service", protocol.Service{Unit: unit, State: protocol.ServiceFailed}, []string{"service", "logs", "dns", "--namespace", "dev"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeEngine(t, answer(c.answer))
			var status int
			var out, stderr string
			for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
				if status, out, stderr = cli(c.args...); strings.Contains(out, "cannot open drive") {
					break
				}
			}
			if status != 0 || stderr != "" || !strings.Contains(out, "cannot open drive\n") || strings.Contains(out, "the other's cause") {
				t.Fatalf("exit %d, output %q, error %q", status, out, stderr)
			}
		})
	}
}

func TestAStoppedServersLogsShowTheJournalWhenItsLastRunFailed(t *testing.T) {
	const starting, stopping, failed = "7d4958e842da4a758f6c1cdc7b36dcc5", "de5b426a63be47a7b6ac3eaac82e2f6f", "d9b373ed55a64feb8242e02dbe79a49c"
	const shown = "Server srv-7f3a is stopped, and its last run failed. Its journal follows.\ncannot open drive\nSerial console (may include earlier boots)\n"
	for _, c := range []struct {
		name, want string
		events     []string
	}{
		{"failed", shown, []string{starting, failed}},
		{"failed before it started", shown, []string{failed}},
		{"power cut", "", []string{stopping, failed}},
		{"ran after a failure", "", []string{failed, starting}},
		{"never started", "", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			fakeEngine(t, answer(protocol.Server{ID: "srv-7f3a", Files: dir, VM: protocol.VMStopped, Unit: "vm.service"}))
			if err := os.WriteFile(filepath.Join(dir, protocol.ConsoleFile), []byte("boot"), 0600); err != nil {
				t.Fatal(err)
			}
			events := ""
			for _, id := range c.events {
				events += id + "\n"
			}
			script := "#!/bin/sh\ncase \"$*\" in\n*MESSAGE_ID=*) printf '%s' '" + events + "' ;;\n*SYSLOG_IDENTIFIER=vm.service*) echo 'cannot open drive' ;;\nesac\n"
			if err := os.WriteFile(filepath.Join(dir, "journalctl"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
			status, out, stderr := cli("server", "logs", "srv-7f3a")
			if status != 0 || stderr != "" || out != c.want+"boot" {
				t.Fatalf("exit %d, output %q, error %q", status, out, stderr)
			}
		})
	}
}

func TestAStoppedServersLogsTellAFailureFromAStopInTheRealJournal(t *testing.T) {
	if exec.Command("systemctl", "--user", "show-environment").Run() != nil {
		t.Skip("no systemd user session")
	}
	const fails, runs = "echo cannot open drive >&2; exit 1", "exec sleep 300"
	for _, c := range []struct {
		name string
		runs []string
		// failures are the runs that systemd says failed, power cuts too.
		failures int
		failed   bool
	}{
		{"failed", []string{fails}, 1, true},
		{"power cut", []string{runs}, 1, false},
		{"ended by itself after a failure", []string{fails, "exit 0"}, 1, false},
		{"failed after a power cut", []string{runs, fails}, 2, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			unit := fmt.Sprintf("autark8s-dev-test-stopped-%d.service", time.Now().UnixNano())
			systemctl := func(verb string) { _ = exec.Command("systemctl", "--user", verb, "--", unit).Run() }
			for _, script := range c.runs {
				if out, err := exec.Command("systemd-run", "--user", "--quiet", "--unit="+unit, "--property=Type=exec", "--property=KillSignal=SIGKILL", "--", "sh", "-c", script).CombinedOutput(); err != nil {
					t.Fatalf("systemd-run: %v: %s", err, out)
				}
				if script != runs {
					for deadline := time.Now().Add(5 * time.Second); exec.Command("systemctl", "--user", "is-active", "--quiet", "--", unit).Run() == nil && time.Now().Before(deadline); {
						time.Sleep(20 * time.Millisecond)
					}
				}
				systemctl("stop")
				systemctl("reset-failed")
			}
			said := func() string {
				out, _ := exec.Command("journalctl", "--user", "--quiet", "--no-pager", "--output=cat", "USER_UNIT="+unit).Output()
				return string(out)
			}
			for deadline := time.Now().Add(5 * time.Second); strings.Count(said(), "Started ") < len(c.runs) || strings.Count(said(), "Failed with result") < c.failures; time.Sleep(20 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("the journal holds only %q", said())
				}
			}
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, protocol.ConsoleFile), []byte("boot"), 0600); err != nil {
				t.Fatal(err)
			}
			fakeEngine(t, answer(protocol.Server{ID: "srv-7f3a", Files: dir, VM: protocol.VMStopped, Unit: unit}))
			status, out, stderr := cli("server", "logs", "srv-7f3a")
			if status != 0 || stderr != "" || !strings.HasSuffix(out, "boot") || strings.Contains(out, "cannot open drive") != c.failed || !c.failed && out != "boot" {
				t.Fatalf("exit %d, output %q, error %q", status, out, stderr)
			}
		})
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
