// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// addfile.go holds the step that adds a file a snapshot carries to a project that lacks it.

package update

import (
	"os"
	"path/filepath"
)

// AddFile adds Path, relative to the project, with Content, which the snapshot carries as it was written
// for its release. A project that has the file keeps it as it is.
type AddFile struct {
	Path    string
	Content string
}

// Apply writes the file when it is missing and returns it, or returns nothing when the project has it.
func (a AddFile) Apply(env Env) ([]string, error) {
	path := filepath.Join(env.Root, filepath.FromSlash(a.Path))
	if _, err := os.Lstat(path); err == nil {
		return nil, nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, []byte(a.Content), 0o644); err != nil {
		return nil, err
	}
	return []string{a.Path}, nil
}
