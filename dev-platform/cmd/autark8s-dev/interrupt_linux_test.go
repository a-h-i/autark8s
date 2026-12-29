// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// A terminal sends Ctrl+C to every process in its foreground group.
func TestInterruptConsole(t *testing.T) {
	if os.Getenv("AUTARK8S_TEST_CONSOLE") == "1" {
		os.Args = []string{"autark8s-dev", "server", "console", "srv-7f3a", "-f"}
		main()
		return
	}
	dir := t.TempDir()
	fakeEngine(t, withInventory(answer(protocol.Server{ID: "srv-7f3a", Files: dir})))
	if err := os.WriteFile(filepath.Join(dir, "console.log"), []byte("ready"), 0600); err != nil {
		t.Fatal(err)
	}
	tail := `#!/bin/sh
read -r _ _ _ _ group _ < /proc/$$/stat
echo "$group"
exec sleep 30
`
	if err := os.WriteFile(filepath.Join(dir, "tail"), []byte(tail), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	if err := unix.IoctlSetPointerInt(int(master.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(int(master.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	terminal, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestInterruptConsole$")
	cmd.Env = append(os.Environ(), "AUTARK8S_TEST_CONSOLE=1")
	cmd.Stdin = terminal
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var group int
	if _, err := fmt.Fscanln(out, &group); err != nil {
		t.Fatal(err)
	}
	if group == cmd.Process.Pid {
		t.Errorf("Ctrl+C reaches the reader in group %d", group)
	}
	if _, err := master.Write([]byte{3}); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); cmd.ProcessState.ExitCode() != 130 || stderr.Len() != 0 {
		t.Fatalf("exit %v, stderr %q", err, stderr.String())
	}
}
