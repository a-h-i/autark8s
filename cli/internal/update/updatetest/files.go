// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package updatetest holds what the unit tests of internal/update and the suite cli/tests/update both read.
package updatetest

import (
	"os"
	"path/filepath"
	"testing"
)

// ValuesBase is a values file as v0.0.2 shipped it, and ValuesTheirs as the next release does.
const (
	ValuesBase   = "# The values.\nreplicas: 1\nport: 80\nimage: busybox:1.36\n"
	ValuesTheirs = "# The values.\nreplicas: 1\nport: 80\nimage: busybox:1.37\n"
)

// Read returns the text of a file under root.
func Read(t *testing.T, root, file string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, file))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// Write writes a file under root, making its folder.
func Write(t *testing.T, root, file, content string) {
	t.Helper()
	path := filepath.Join(root, file)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
