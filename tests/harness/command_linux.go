// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package harness

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

type Runner struct {
	Logs string
}

type Command struct {
	Args      []string
	Input     string
	Sensitive bool
}

type Result struct {
	Log, Stdout, Stderr string
	Status              int
	Signal              syscall.Signal
	Err                 error
}

func (r Result) Expect(code int, reason string) error {
	switch {
	case r.Err != nil:
		return r.Err
	case r.Log == "":
		return errors.New("missing command result")
	case r.Signal != 0:
		return fmt.Errorf("command stopped by %v", r.Signal)
	case r.Status != code:
		return fmt.Errorf("exit %d, want %d", r.Status, code)
	case code != 0 && reason == "":
		return errors.New("expected refusal needs a reason")
	case !strings.Contains(r.Stderr, reason) && !strings.Contains(r.Stdout, reason):
		return errors.New("missing expected reason: " + reason)
	}
	return nil
}

func (r Runner) Run(ctx context.Context, c Command) Result {
	child, err := r.Start(ctx, c)
	if err != nil {
		return Result{Err: err}
	}
	return child.Wait()
}

type Child struct {
	Log       string
	sensitive bool
	done      chan struct{}
	stop      chan struct{}
	result    Result
}

func (p *Child) Wait() Result {
	<-p.done
	return p.result
}

func (p *Child) Stop() Result {
	select {
	case p.stop <- struct{}{}:
	case <-p.done:
	}
	return p.Wait()
}

func (p *Child) Running() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

// Ready reads the child's private stdout while it runs, or asks about its socket.
func (p *Child) Ready(ctx context.Context, interval time.Duration, ask func(string) Answer) error {
	if p.sensitive {
		return errors.New("readiness unavailable for a sensitive command")
	}
	return Wait(ctx, interval, func(context.Context) Answer {
		if !p.Running() {
			return Permanent("command exited before ready")
		}
		raw, err := os.ReadFile(filepath.Join(p.Log, "stdout"))
		if err != nil {
			return Permanent("cannot read readiness output")
		}
		answer := ask(string(raw))
		if !p.Running() {
			return Permanent("command exited before ready")
		}
		return answer
	})
}

var ErrMissingTool = errors.New("command could not start: executable missing")

func (r Runner) Start(ctx context.Context, c Command) (*Child, error) {
	deadline, ok := ctx.Deadline()
	if !ok {
		return nil, errors.New("command requires a deadline")
	}
	if err := expired(ctx, deadline); err != nil {
		return nil, err
	}
	if len(c.Args) == 0 || c.Args[0] == "" {
		return nil, ErrMissingTool
	}
	if r.Logs == "" {
		return nil, errors.New("missing private log directory")
	}
	dir, err := os.MkdirTemp(r.Logs, "command-")
	if err != nil {
		return nil, errors.New("cannot create command log")
	}
	cmd := exec.Command(c.Args[0], c.Args[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = time.Second
	if c.Input != "" {
		cmd.Stdin = strings.NewReader(c.Input)
	}
	var out, diag strings.Builder
	if c.Sensitive {
		if err := os.WriteFile(filepath.Join(dir, "omitted"), nil, 0600); err != nil {
			return nil, errors.New("cannot mark omitted output")
		}
		cmd.Stdout, cmd.Stderr = &out, &diag
	} else {
		stdout, err := os.OpenFile(filepath.Join(dir, "stdout"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return nil, errors.New("cannot open stdout log")
		}
		defer stdout.Close()
		stderr, err := os.OpenFile(filepath.Join(dir, "stderr"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return nil, errors.New("cannot open stderr log")
		}
		defer stderr.Close()
		cmd.Stdout, cmd.Stderr = stdout, stderr
	}
	if err := cmd.Start(); err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, exec.ErrNotFound) {
			return nil, ErrMissingTool
		}
		return nil, errors.New("command could not start")
	}
	p := &Child{Log: dir, sensitive: c.Sensitive, done: make(chan struct{}), stop: make(chan struct{})}
	go func() {
		defer close(p.done)
		p.result = p.supervise(ctx, cmd)
		if c.Sensitive {
			p.result.Stdout, p.result.Stderr = out.String(), diag.String()
			return
		}
		stdout, e1 := os.ReadFile(filepath.Join(dir, "stdout"))
		stderr, e2 := os.ReadFile(filepath.Join(dir, "stderr"))
		if e1 != nil || e2 != nil {
			p.result.Err = errors.Join(p.result.Err, errors.New("cannot read command log"))
		}
		p.result.Stdout, p.result.Stderr = string(stdout), string(stderr)
	}()
	return p, nil
}

// Wait without reaping so the group ID cannot be reused until after the last signal.
func exited(pid int) <-chan error {
	done := make(chan error, 1)
	go func() {
		var info unix.Siginfo
		for {
			err := unix.Waitid(unix.P_PID, pid, &info, unix.WEXITED|unix.WNOWAIT, nil)
			if err != unix.EINTR {
				done <- err
				return
			}
		}
	}()
	return done
}

func (p *Child) supervise(ctx context.Context, cmd *exec.Cmd) Result {
	pid := cmd.Process.Pid
	done := exited(pid)
	res := Result{Log: p.Log}
	select {
	case res.Err = <-done:
	case <-ctx.Done():
		res.Err = ctx.Err()
		stopGroup(pid, done)
	case <-p.stop:
		stopGroup(pid, done)
	}
	if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
		res.Err = errors.Join(res.Err, err)
	}
	var exit *exec.ExitError
	if err := cmd.Wait(); err != nil && !errors.As(err, &exit) {
		res.Err = errors.Join(res.Err, errors.New("command wait failed"))
	}
	if res.Err == nil {
		res.Err = ctx.Err()
	}
	res.Status = cmd.ProcessState.ExitCode()
	if status, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		res.Signal = status.Signal()
	}
	return res
}

func stopGroup(pid int, done <-chan error) {
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	select {
	case <-done:
	case <-time.After(time.Second):
	}
}
