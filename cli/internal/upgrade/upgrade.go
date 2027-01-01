// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package upgrade runs `talosctl upgrade-k8s`, follows the steps it prints, and stops it when one takes too long.
package upgrade

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// Limit is how long the start, one image pull, one component on one node, and the manifests may each take; a test shortens it.
var Limit = 10 * time.Minute

// stopDelay is how long a talosctl that was told to stop has before it is killed.
const stopDelay = 5 * time.Second

var errLimit = errors.New("a step took too long")

// Run is one upgrade of a cluster's Kubernetes to Version, with a talosconfig whose endpoint is the cluster's API name.
type Run struct {
	Env                  tool.Env
	Talosconfig, Version string
	Out, ErrOut          io.Writer
}

// TooLong is the error of a talosctl stopped at the limit.
type TooLong struct {
	Step Step
}

func (e TooLong) Error() string { return "a step of talosctl's took more than " + Lasting(Limit) }

// Do runs talosctl, with --dry-run when dryRun, and returns what it showed. No talosctl of its own is left running when it returns.
func (r Run) Do(ctx context.Context, dryRun bool) (Progress, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	// The control plane that takes the connection gives the kubeconfig, so no particular one has to be up.
	args := []string{"--talosconfig", r.Talosconfig, "upgrade-k8s", "--nodes", "127.0.0.1", "--to", r.Version}
	if dryRun {
		args = append(args, "--dry-run")
	}
	cmd := r.Env.Command(ctx, "talosctl", args...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = stopDelay

	var mu sync.Mutex
	progress := newProgress()
	clock := time.AfterFunc(Limit, func() { cancel(errLimit) })
	defer clock.Stop()
	read := func(line string) {
		if progress.read(line) {
			clock.Reset(Limit)
		}
	}
	stdout := &lines{mu: &mu, to: r.Out, read: read}
	stderr := &lines{mu: &mu, to: r.ErrOut, read: read}
	// One writer for both gives talosctl one pipe, which keeps the order of its lines.
	if SamePlace(r.Out, r.ErrOut) {
		stderr = stdout
	}
	cmd.Stdout, cmd.Stderr = stdout, stderr

	err := cmd.Run()
	stdout.end()
	stderr.end()
	switch {
	case err == nil:
		return progress, nil
	case errors.Is(context.Cause(ctx), errLimit):
		return progress, TooLong{progress.step}
	case ctx.Err() != nil:
		return progress, ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return progress, fmt.Errorf("talosctl upgrade-k8s failed with %w: what it said was printed, and is not repeated here", err)
	}
	return progress, fmt.Errorf("talosctl upgrade-k8s: %w", err)
}

// SamePlace says whether what is written to a and to b is read in one place, as in a terminal.
func SamePlace(a, b io.Writer) bool {
	x, isFile := a.(*os.File)
	y, isToo := b.(*os.File)
	if !isFile || !isToo {
		return a == b
	}
	of, errX := x.Stat()
	other, errY := y.Stat()
	return errX == nil && errY == nil && os.SameFile(of, other)
}

// lines passes a stream on a whole line at a time, printable, and reads each line.
type lines struct {
	mu   *sync.Mutex
	to   io.Writer
	read func(string)
	rest []byte
}

// Write never fails: a reader that is gone must not stop the reading of talosctl's steps.
func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.rest = append(l.rest, p...)
	for {
		line, rest, found := bytes.Cut(l.rest, []byte("\n"))
		if !found {
			return len(p), nil
		}
		l.pass(line, "\n")
		l.rest = rest
	}
}

// end passes on the line a stream ended in without a newline.
func (l *lines) end() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.rest) > 0 {
		l.pass(l.rest, "")
		l.rest = nil
	}
}

func (l *lines) pass(line []byte, newline string) {
	text := printable.Tabbed(string(line))
	_, _ = io.WriteString(l.to, text+newline)
	l.read(text)
}

// Lasting is d as a message says it.
func Lasting(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		return fmt.Sprintf("%d minutes", d/time.Minute)
	}
	return d.String()
}
