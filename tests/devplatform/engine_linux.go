// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package devplatform

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/a-h-i/autark8s/tests/harness"
)

type Engine struct {
	runner  harness.Runner
	socket  string
	command []string
	child   *harness.Child
	logs    []string
}

type EngineConfig struct {
	Socket, Group, StateHome, Executable string
	ActivateNow                          bool
}

// sg takes a single shell command. Quote every supplied path as one literal argument.
func NewEngine(r harness.Runner, c EngineConfig) *Engine {
	args := []string{"systemd-socket-activate"}
	if c.ActivateNow {
		args = append(args, "--now")
	}
	args = append(args, "--listen="+c.Socket, "--setenv=HOME", "--setenv=PATH", "--setenv=XDG_RUNTIME_DIR", "--setenv=XDG_STATE_HOME="+c.StateHome, c.Executable)
	for i, arg := range args {
		args[i] = "'" + strings.ReplaceAll(arg, "'", `'"'"'`) + "'"
	}
	return &Engine{runner: r, socket: c.Socket, command: []string{"sg", c.Group, "-c", "umask 077; exec " + strings.Join(args, " ")}}
}

func (e *Engine) removeSocket() error {
	info, err := os.Lstat(e.socket)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSocket == 0 {
		return errors.New("engine socket path holds another file")
	}
	return os.Remove(e.socket)
}

// Keep can restart an idle engine, but a crash must fail the current proof.
func (e *Engine) Keep(ctx context.Context) error {
	if e.child != nil {
		if e.child.Running() {
			return nil
		}
		if err := e.child.Wait().Expect(0, ""); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(e.socket), 0700); err != nil {
		return err
	}
	if err := e.removeSocket(); err != nil {
		return err
	}
	child, err := e.runner.Start(ctx, harness.Command{Args: e.command})
	if err != nil {
		return err
	}
	e.child = child
	e.logs = append(e.logs, filepath.Join(child.Log, "stderr"))
	ready, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	err = child.Ready(ready, 100*time.Millisecond, func(string) harness.Answer {
		info, err := os.Lstat(e.socket)
		if os.IsNotExist(err) {
			return harness.No("engine socket absent")
		}
		if err != nil || info.Mode()&os.ModeSocket == 0 {
			return harness.Permanent("cannot open engine socket")
		}
		return harness.Yes()
	})
	if err != nil {
		return errors.Join(err, e.Stop())
	}
	return nil
}

func (e *Engine) Stop() error {
	var err error
	if e.child != nil {
		result := e.child.Stop()
		e.child = nil
		err = result.Err
		if err == nil && result.Signal != syscall.SIGTERM && result.Status != 0 {
			err = result.Expect(0, "")
		}
	}
	return errors.Join(err, e.removeSocket())
}

func (e *Engine) Log() (string, error) {
	var all strings.Builder
	for _, path := range e.logs {
		data, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		all.Write(data)
	}
	return all.String(), nil
}
