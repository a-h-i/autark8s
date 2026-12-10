// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// replacefile.go holds the step that moves a file the project still has as an earlier release wrote it to the
// release's shape.

package update

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// ReplaceFile replaces each file matching Glob, relative to the project, whose content is Old with New. A file
// that already has New, and a project with no match, are left alone. A file that is neither, because the
// project changed it, is left as it is and named in the update's output with Edited, which tells the person what to do.
type ReplaceFile struct {
	Glob     string
	Old, New string
	Edited   string
}

// Apply rewrites the files that still hold Old and returns them.
func (r ReplaceFile) Apply(env Env) ([]string, error) {
	matches, err := filepath.Glob(filepath.Join(env.Root, filepath.FromSlash(r.Glob)))
	if err != nil {
		return nil, err
	}
	sort.Strings(matches)
	var changed []string
	for _, path := range matches {
		rel, err := filepath.Rel(env.Root, path)
		if err != nil {
			return nil, err
		}
		rel = filepath.ToSlash(rel)
		doc, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		switch string(doc) {
		case r.New:
		case r.Old:
			info, err := os.Stat(path)
			if err != nil {
				return nil, err
			}
			if err := os.WriteFile(path, []byte(r.New), info.Mode().Perm()); err != nil {
				return nil, err
			}
			changed = append(changed, rel)
		default:
			if env.Out != nil {
				fmt.Fprintf(env.Out, "%s was changed by the project and is left as it is: %s\n", rel, r.Edited)
			}
		}
	}
	return changed, nil
}
