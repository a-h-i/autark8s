// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package synctrace writes the trace of one cluster sync: what it read, its plan, how each step ended, and each command it ran.
// A trace holds no secret: letin.go has all that may enter one.
package synctrace

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/clustersync"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// Trace is the trace of one sync, written as it goes. One that is nil records nothing.
type Trace struct {
	mu   sync.Mutex
	file *os.File
	// fault is the first write that failed.
	fault    error
	commands int
	// root is the project's folder, which the trace calls <project>; it is set before the first command.
	root string
}

// Create makes the trace's file, which only its owner can read, and refuses a path where something is.
func Create(path, version string) (*Trace, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	t := &Trace{file: file}
	t.write(fmt.Sprintf("autark8s %s, cluster sync, %s, times in UTC\n", version, time.Now().UTC().Format(time.DateOnly)))
	if t.fault != nil {
		return nil, errors.Join(t.fault, file.Close(), os.Remove(path))
	}
	return t, nil
}

// Project says which project's cluster is synced.
func (t *Trace) Project(root, cluster string) {
	if t == nil {
		return
	}
	t.root = root
	t.add("cluster " + cluster)
}

// Watch records each command, as it starts and as it ends.
func (t *Trace) Watch() tool.Watch {
	if t == nil {
		return nil
	}
	return func(name string, args []string) func(*os.ProcessState, error) {
		t.mu.Lock()
		t.commands++
		command := fmt.Sprintf("command %d", t.commands)
		t.mu.Unlock()
		t.add(command + ": " + t.command(name, args))
		begun := time.Now()
		return func(state *os.ProcessState, err error) {
			took := time.Since(begun).Round(time.Millisecond)
			if state == nil {
				t.add(fmt.Sprintf("%s did not start: %s", command, t.words(err)))
				return
			}
			t.add(fmt.Sprintf("%s ended: %s, after %s", command, state, took))
		}
	}
}

// Files records files that would change.
func (t *Trace) Files(files []entail.Change) {
	if len(files) == 0 {
		return
	}
	var lines []string
	for _, c := range files {
		lines = append(lines, fmt.Sprintf("%s %s", c.Action, c.Path))
	}
	t.add("files that would change:", lines...)
}

// Read records the facts that the sync read.
func (t *Trace) Read(f clustersync.Facts) { t.add("read:", known(f)...) }

// Upgraded records the facts as a finished upgrade leaves them.
func (t *Trace) Upgraded(f clustersync.Facts) {
	t.add("worked out after the upgrade, not read again:", nodes(f)...)
}

// Checked records the health that an upgrade's check read, and what an upgrade that stopped had finished.
func (t *Trace) Checked(c clustersync.Checked) {
	if t == nil {
		return
	}
	if len(c.Finished) > 0 {
		t.add("the upgrade had finished, on each node:", finished(c.Finished)...)
	}
	// A check that was cut off read nothing.
	if c.Health.Cluster != "" {
		t.add("health of etcd and the nodes:", t.health(c.Health)...)
	}
}

// Planned records the list that the operator sees.
func (t *Trace) Planned(p syncplan.Plan) { t.add("plan:", p.List()...) }

// Answered records the question and what came of it.
func (t *Trace) Answered(question, answer string) {
	t.add("asked: " + question + " " + answer)
}

// Step records that a step started or how it ended.
func (t *Trace) Step(r syncplan.Result) {
	if t == nil {
		return
	}
	line := fmt.Sprintf("step %s: %s", r.ID, r.State)
	if r.Err != nil {
		line += ": " + t.words(r.Err)
	}
	t.add(line)
}

// End records how the sync ended and closes the file. Its error is the first write that failed.
func (t *Trace) End(err error) error {
	if t == nil {
		return nil
	}
	if err != nil {
		t.add("sync ended: " + t.words(err))
	} else {
		t.add("sync ended well")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if closed := t.file.Close(); t.fault == nil {
		t.fault = closed
	}
	return t.fault
}

// add writes a line with the time, and below it those that belong to it, each further in.
func (t *Trace) add(line string, more ...string) {
	if t == nil {
		return
	}
	text := strings.Join(append([]string{line}, more...), "\n")
	text = strings.ReplaceAll(printable.Tabbed(text), "\n", "\n    ")
	t.write(time.Now().UTC().Format("15:04:05.000") + "  " + text + "\n")
}

func (t *Trace) write(text string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, err := t.file.WriteString(text); t.fault == nil {
		t.fault = err
	}
}
