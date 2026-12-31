// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// snapshot is what paths of a project held before a write, for putting them back. Its zero value holds nothing.
type snapshot struct {
	root  string
	paths []string
	// content has no entry for a path that did not exist.
	content map[string][]byte
	// wrote is the text a path got since; with any other text the path is left as it is. A path without an entry is always put back.
	wrote map[string][]byte
	// folders are those above the paths that existed.
	folders map[string]bool
}

// keep reads what each path holds now; each is a file, or does not exist.
func keep(root string, paths []string) (snapshot, error) {
	k := snapshot{root: root, paths: paths, content: map[string][]byte{}, folders: existingFolders(root, paths)}
	for _, path := range paths {
		content, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return snapshot{}, err
		}
		k.content[path] = content
	}
	return k, nil
}

// restore puts every path back, going on past a failure, and returns what it could not undo.
func (k snapshot) restore() error {
	var failed []error
	for _, path := range k.paths {
		content, existed := k.content[path]
		if !existed {
			failed = append(failed, os.RemoveAll(path), removeNewParents(k.root, filepath.Dir(path), k.folders))
			continue
		}
		now, err := os.ReadFile(path)
		wrote, written := k.wrote[path]
		switch {
		case err == nil && bytes.Equal(now, content):
		case written && (err != nil || !bytes.Equal(now, wrote)):
			failed = append(failed, fmt.Errorf("%s changed since this run wrote it, and is left as it is now", path), err)
		default:
			failed = append(failed, os.WriteFile(path, content, 0o644))
		}
	}
	return errors.Join(failed...)
}

// existingFolders returns the folders between root and each path that exist.
func existingFolders(root string, paths []string) map[string]bool {
	existed := map[string]bool{root: true}
	for _, path := range paths {
		for dir := filepath.Dir(path); !existed[dir] && len(dir) > len(root); dir = filepath.Dir(dir) {
			if info, err := os.Stat(dir); err == nil && info.IsDir() {
				existed[dir] = true
			}
		}
	}
	return existed
}

// removeNewParents removes dir and each folder above it while it is empty and was not in existed.
func removeNewParents(root, dir string, existed map[string]bool) error {
	for ; len(dir) > len(root) && !existed[dir]; dir = filepath.Dir(dir) {
		switch err := os.Remove(dir); {
		case errors.Is(err, syscall.ENOTEMPTY):
			return nil
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return err
		}
	}
	return nil
}
