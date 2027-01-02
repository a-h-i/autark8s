// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package unlock answers a host's initramfs passphrase prompt over SSH, through a terminal of its own.
package unlock

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/creack/pty"

	"github.com/a-h-i/autark8s/cli/internal/openssh"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// checked holds whatever options follow it: ssh takes the first value it is given for an option.
var checked = []string{"-o", "StrictHostKeyChecking=yes", "-o", "BatchMode=yes"}

const (
	pending   = `test -e /etc/initrd-release && grep -h "^Message=" /run/systemd/ask-password/ask.* 2>/dev/null`
	initramfs = "test -e /etc/initrd-release"
	installed = "test ! -e /etc/initrd-release"
)

// troubleshooting is the page for a host that does not come back.
const troubleshooting = "https://autark8s.org/docs/latest/troubleshooting/host-boot-and-unlock/"

// ErrRefused is the error of a host that still asks for a passphrase after it was given one.
var ErrRefused = errors.New("the passphrase was not accepted")

// Unlocker unlocks hosts; Defaults holds the waits a real host needs.
type Unlocker struct {
	// Env is the environment ssh runs in.
	Env []string
	// SSHOptions go to ssh after the options that turn connection sharing off and check the host's key.
	// -S or -M among them turn sharing back on.
	SSHOptions []string
	// Err receives a line when a host is waited for, and what it printed when it asked for nothing.
	Err io.Writer
	// PromptWait is how long a connection may take to show the prompt.
	PromptWait time.Duration
	// Quiet is how long the terminal stays quiet before the passphrase is typed.
	Quiet time.Duration
	// AfterWait is how long the host may take to finish after the passphrase.
	AfterWait time.Duration
	// Settle is how long the boot is given to open the other volumes before the host is asked whether it still asks.
	Settle time.Duration
	// AskWait is how long an initramfs that answers SSH may take to ask: with a mirror's drive gone, dracut waits 120 seconds for it.
	AskWait time.Duration
	// BackWait is how long the host may take, once unlocked, until its installed system answers SSH.
	BackWait time.Duration
	// TryWait is how long one try to reach the installed system may take.
	TryWait time.Duration
}

// Defaults are the waits a real host needs.
var Defaults = Unlocker{PromptWait: 30 * time.Second, Quiet: 500 * time.Millisecond, AfterWait: 60 * time.Second, Settle: 8 * time.Second, AskWait: 4 * time.Minute, BackWait: 10 * time.Minute, TryWait: 30 * time.Second}

// Host types passphrase, without its trailing newlines, at the prompt of the host at address, only after the host asks for it.
func (u Unlocker) Host(ctx context.Context, address string, passphrase []byte) error {
	passphrase = bytes.TrimRight(passphrase, "\n")
	if len(bytes.TrimSpace(passphrase)) == 0 {
		return fmt.Errorf("the passphrase of %s is empty: nothing was sent", address)
	}
	deadline := time.Now().Add(u.AskWait)
	var s *session
	var err error
	waiting := false
	for {
		if s, err = u.connect(ctx, address); err != nil {
			return err
		}
		seen, eof := s.readUntil(hasPrompt, u.PromptWait)
		if hasPrompt(seen) {
			break
		}
		if !eof {
			s.stop()
		}
		code := s.wait()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if eof && code == 0 && time.Now().Before(deadline) && u.inInitramfs(ctx, address) {
			if !waiting {
				waiting = true
				fmt.Fprintf(u.Err, "%s does not ask for its passphrase yet: waiting up to %.0f minutes. With a drive of its mirror gone, it asks after about two.\n", address, u.AskWait.Minutes())
			}
			pause(ctx, 2*time.Second)
			continue
		}
		u.Err.Write(seen)
		return fmt.Errorf("%s asked for no passphrase: nothing was sent", address)
	}
	s.readUntil(func([]byte) bool { return false }, u.Quiet)
	if _, err := s.terminal.Write(append(slices.Clip(passphrase), '\r')); err != nil {
		s.stop()
		s.wait()
		return err
	}
	after, eof := s.readUntil(hasPrompt, u.AfterWait)
	if !eof {
		s.stop()
		s.wait()
		if hasPrompt(after) {
			return fmt.Errorf("%s asked again: %w", address, ErrRefused)
		}
		return fmt.Errorf("%s did not finish within %s of the passphrase", address, u.AfterWait)
	}
	code := s.wait()
	if ctx.Err() != nil {
		return unchecked(ctx, address)
	}
	if code != 0 {
		return fmt.Errorf("ssh to %s ended with exit code %d after the passphrase", address, code)
	}
	pause(ctx, u.Settle)
	out, err := u.ssh(ctx, address, pending)
	if ctx.Err() != nil {
		return unchecked(ctx, address)
	}
	var asking []string
	for _, line := range strings.Split(string(out), "\n") {
		if message, ok := strings.CutPrefix(line, "Message="); ok {
			asking = append(asking, message)
		}
	}
	if err == nil && len(asking) > 0 {
		return fmt.Errorf("%s is still asking: %w, or another volume asks first:\n  %s", address, ErrRefused, strings.Join(asking, "\n  "))
	}
	return nil
}

// Back waits until the installed system of the host at address, whose passphrase was accepted, answers over SSH.
func (u Unlocker) Back(ctx context.Context, address string) error {
	waited, cancel := context.WithTimeout(ctx, u.BackWait)
	defer cancel()
	var last error
	for {
		try, done := context.WithTimeout(waited, u.TryWait)
		_, err := u.ssh(try, address, installed)
		done()
		if err == nil {
			return nil
		}
		// The try that the end of the wait cut short says nothing of the host.
		if last == nil || waited.Err() == nil {
			last = err
		}
		pause(waited, 2*time.Second)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if waited.Err() != nil {
			return fmt.Errorf("%s accepted its passphrase, but its system did not answer over SSH within %.0f minutes: see %s\n  the last try: %s", address, u.BackWait.Minutes(), troubleshooting, why(last))
		}
	}
}

// why says what a try to reach the installed system ended on, in one line.
func why(err error) string {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return err.Error()
	}
	if exit.ExitCode() == 1 {
		return "the initramfs still answers"
	}
	lines := strings.Split(strings.TrimSpace(string(exit.Stderr)), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
		return last
	}
	return err.Error()
}

// unchecked is the error of a run cut off once the passphrase was typed.
func unchecked(ctx context.Context, address string) error {
	return fmt.Errorf("%w after the passphrase was sent to %s: whether it was accepted is not known", ctx.Err(), address)
}

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func (u Unlocker) inInitramfs(ctx context.Context, address string) bool {
	_, err := u.ssh(ctx, address, initramfs)
	return err == nil
}

// ssh runs command on the host and returns its output.
func (u Unlocker) ssh(ctx context.Context, address, command string) ([]byte, error) {
	args := append(append(openssh.Options(checked...), "-o", "ConnectTimeout=5"), u.SSHOptions...)
	cmd := exec.CommandContext(ctx, "ssh", append(args, "root@"+address, command)...)
	cmd.Env = u.Env
	// A proxy that outlives a stopped ssh holds its pipes open.
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	// ssh succeeded, and only such a proxy is left.
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	if err != nil {
		tool.AwaitCancel(ctx)
	}
	return out, err
}

// session is the password agent's prompt on the host, in a terminal of its own.
type session struct {
	cmd      *exec.Cmd
	terminal *os.File
	chunks   chan []byte
}

func (u Unlocker) connect(ctx context.Context, address string) (*session, error) {
	args := append(append(append(openssh.Options("-tt"), checked...), "-o", "ConnectTimeout=10"), u.SSHOptions...)
	cmd := exec.CommandContext(ctx, "ssh", append(args, "root@"+address, "systemd-tty-ask-password-agent", "--query")...)
	cmd.Env = u.Env
	terminal, err := pty.Start(cmd)
	if err != nil {
		return nil, err
	}
	s := &session{cmd: cmd, terminal: terminal, chunks: make(chan []byte)}
	go func() {
		defer close(s.chunks)
		for {
			buf := make([]byte, 4096)
			n, err := terminal.Read(buf)
			if n > 0 {
				s.chunks <- buf[:n]
			}
			if err != nil {
				return
			}
		}
	}()
	return s, nil
}

// readUntil reads the terminal until done holds for what it read, the terminal ends, or nothing comes for timeout.
func (s *session) readUntil(done func([]byte) bool, timeout time.Duration) (seen []byte, eof bool) {
	for !done(seen) {
		select {
		case chunk, ok := <-s.chunks:
			if !ok {
				return seen, true
			}
			seen = append(seen, chunk...)
		case <-time.After(timeout):
			return seen, false
		}
	}
	return seen, false
}

func (s *session) stop() { s.cmd.Process.Signal(syscall.SIGTERM) }

// wait waits for ssh to end, closes the terminal and returns ssh's exit code.
func (s *session) wait() int {
	err := s.cmd.Wait()
	s.terminal.Close()
	// A proxy that outlives ssh can keep the terminal read blocked even after Close.
	go func() {
		for range s.chunks {
		}
	}()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	if err != nil {
		return -1
	}
	return 0
}

func hasPrompt(seen []byte) bool { return bytes.Contains(bytes.ToLower(seen), []byte("passphrase")) }
