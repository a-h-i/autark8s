// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package report prints what a command did to the project, naming each file relative to the project's root.
package report

import (
	"fmt"
	"io"
	"path/filepath"
)

// Path is path relative to the project's root, with forward slashes; path itself when it is not under root.
func Path(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(rel)
}

// Created prints a "created" line for each path.
func Created(w io.Writer, root string, paths ...string) {
	for _, path := range paths {
		fmt.Fprintf(w, "created %s\n", Path(root, path))
	}
}

// Changed prints a "changed" line for each path.
func Changed(w io.Writer, root string, paths ...string) {
	for _, path := range paths {
		fmt.Fprintf(w, "changed %s\n", Path(root, path))
	}
}
