// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package etcdsnapshot

import (
	"bufio"
	"bytes"
	"context"
	"encoding/gob"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// childName is the name this program has as the child that reads a database.
const childName = "autark8s-read-etcd-snapshot"

// answer is what the child found, or why it refused.
type answer struct {
	Found         Snapshot
	Damage, Fault string
}

// The child is this program under another name, so it answers before anything else of the program starts.
func init() {
	if len(os.Args) != 2 || os.Args[0] != childName {
		return
	}
	found, err := state(os.Args[1])
	said := answer{Found: found}
	if damage := new(notWhole); errors.As(err, damage) {
		said.Damage = damage.why
	} else if err != nil {
		said.Fault = err.Error()
	}
	if err := gob.NewEncoder(os.Stdout).Encode(said); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

// readDatabase reads the plain snapshot in a child process: etcd's reader ends its whole process on some damaged databases.
func readDatabase(ctx context.Context, plain string) (Snapshot, error) {
	self, err := os.Executable()
	if err != nil {
		return Snapshot{}, err
	}
	child := exec.CommandContext(ctx, self)
	child.Args = []string{childName, plain}
	child.Env = append(os.Environ(), "GOTRACEBACK=none")
	var out, errs bytes.Buffer
	child.Stdout, child.Stderr = &out, &errs
	if err := child.Run(); err != nil {
		if ctx.Err() != nil {
			return Snapshot{}, ctx.Err()
		}
		return Snapshot{}, crashed(crashLine(errs.Bytes()), err)
	}
	var said answer
	if err := gob.NewDecoder(&out).Decode(&said); err != nil {
		return Snapshot{}, fmt.Errorf("the reading of its database gave no answer: %w", err)
	}
	switch {
	case said.Damage != "":
		return Snapshot{}, notWhole{said.Damage}
	case said.Fault != "":
		return Snapshot{}, errors.New(said.Fault)
	}
	return said.Found, nil
}

// crashed is the fault of a child that crashed with the line, or ended with err without one. Go's fatal errors are also those of
// a machine without memory or threads, so none counts as damage.
func crashed(line string, err error) error {
	switch {
	case strings.HasPrefix(line, "fatal error: "):
		return fmt.Errorf("its database could not be read: %s", line)
	case line != "":
		return notWhole{"its database can't be read: " + line}
	}
	return fmt.Errorf("the reading of its database ended early: %w", err)
}

// crashLine is the line with which Go says why a process crashed, or empty.
func crashLine(errs []byte) string {
	lines := bufio.NewScanner(bytes.NewReader(errs))
	for lines.Scan() {
		line := lines.Text()
		if strings.HasPrefix(line, "panic: ") || strings.HasPrefix(line, "fatal error: ") || strings.HasPrefix(line, "unexpected fault address") {
			return line
		}
	}
	return ""
}
