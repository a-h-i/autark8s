// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/terminal"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

const (
	interruptedCode = 130
	// patience is how long an interrupted command may go on without a tool that it waits for.
	patience = 3 * time.Second
)

// interruptible returns a context that the first Ctrl-C, SIGTERM or closed terminal cancels; ignored then gets an error if the command goes on.
func interruptible(parent context.Context) (ctx context.Context, ignored <-chan error) {
	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	// nohup starts the command with SIGHUP ignored.
	if !signal.Ignored(syscall.SIGHUP) {
		signals = append(signals, syscall.SIGHUP)
	}
	received := make(chan os.Signal, 1)
	signal.Notify(received, signals...)
	ctx, cancel := context.WithCancel(parent)
	tool.StopWith(ctx)
	gaveUp := make(chan error, 1)
	go func() {
		<-received
		// Ctrl-C ends the reader of a pipe too, and writing to it must not cut the cleanup short.
		signal.Ignore(syscall.SIGPIPE)
		cancel()
		began, said := time.Now(), false
		for waited := began; time.Since(waited) < patience; time.Sleep(50 * time.Millisecond) {
			name, running := tool.Running()
			if !running {
				continue
			}
			waited = time.Now()
			if !said && name != "" && time.Since(began) >= patience {
				fmt.Fprintf(terminal.Stderr, "autark8s: waiting for `%s` to end\n", name)
				said = true
			}
		}
		gaveUp <- errors.New("the command did not stop by itself, so a change it was making may be half made. What it started may still be running")
	}()
	return ctx, gaveUp
}

// interruption says that the run that ended with err was interrupted, and what err adds; it is empty when the autark8s that update started has said it.
func interruption(err error, changing bool) string {
	exit, bare := err.(*exec.ExitError)
	if bare && exit.ExitCode() == interruptedCode {
		return ""
	}
	if bare || err == context.Canceled {
		if changing {
			return "interrupted: the change may be half made; run the command again without --apply to see what it would still do"
		}
		return "interrupted"
	}
	canceled := context.Canceled.Error()
	text := strings.ReplaceAll(err.Error(), ": "+canceled, "")
	if rest, ok := strings.CutPrefix(text, canceled); ok {
		return "interrupted" + rest
	}
	return "interrupted: " + strings.ReplaceAll(text, canceled, "interrupted")
}
