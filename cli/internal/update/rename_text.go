// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// rename_text.go holds the step that rewrites the command names a project's own files carry.

package update

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/textfile"
)

// RenameText replaces each Old with its New in the files at Path, a pattern as filepath.Glob takes it, which a project may
// lack. The pairs are the command names as text, so a file that already holds the new names, or never held the old, is left alone.
type RenameText struct {
	Path  string
	Pairs [][2]string
	// Unless, when set, leaves alone a file that holds it.
	Unless string
}

// Apply rewrites the files and returns those that held an old name.
func (r RenameText) Apply(env Env) ([]string, error) {
	paths, err := fs.Glob(os.DirFS(env.Root), r.Path)
	if err != nil {
		return nil, err
	}
	var changed []string
	for _, rel := range paths {
		path := filepath.Join(env.Root, rel)
		doc, err := textfile.Read(path)
		if err != nil {
			return changed, err
		}
		if r.Unless != "" && strings.Contains(string(doc), r.Unless) {
			continue
		}
		out := string(doc)
		for _, pair := range r.Pairs {
			out = strings.ReplaceAll(out, pair[0], pair[1])
		}
		if out == string(doc) {
			continue
		}
		changed = append(changed, rel)
		if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
			return changed, err
		}
	}
	return changed, nil
}
