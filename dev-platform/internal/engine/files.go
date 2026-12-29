// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// serverFiles lays out each server's folder of files, and its QMP socket in the runtime folder.
type serverFiles struct {
	dir, runtime string
}

func (f serverFiles) folder(id string) string { return filepath.Join(f.dir, id) }
func (f serverFiles) drive(id string, i int) string {
	return filepath.Join(f.folder(id), fmt.Sprintf("drive%d.raw", i))
}
func (f serverFiles) vars(id string) string { return filepath.Join(f.folder(id), "efivars.fd") }
func (f serverFiles) seed(id string) string { return filepath.Join(f.folder(id), "seed.iso") }
func (f serverFiles) console(id string) string {
	return filepath.Join(f.folder(id), protocol.ConsoleFile)
}
func (f serverFiles) qmp(id string) string { return filepath.Join(f.runtime, id+".qmp") }

// markStart adds a line to a server's console log that says when a start begins, on a line of its own.
func (f serverFiles) markStart(id string, at time.Time) error {
	log, err := os.OpenFile(f.console(id), os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	info, err := log.Stat()
	if err != nil {
		return err
	}
	mark := fmt.Sprintf("--- autark8s-dev: %s starts at %s ---\n", id, at.Format(time.RFC3339))
	if info.Size() > 0 {
		last := make([]byte, 1)
		if _, err := log.ReadAt(last, info.Size()-1); err != nil {
			return err
		}
		if last[0] != '\n' {
			mark = "\n" + mark
		}
	}
	_, err = log.WriteString(mark)
	return err
}

// remove removes a server's folder and its QMP socket, either of which may be gone already.
func (f serverFiles) remove(id string) error {
	return errors.Join(os.RemoveAll(f.folder(id)), removeIfThere(f.qmp(id)))
}

func removeIfThere(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
