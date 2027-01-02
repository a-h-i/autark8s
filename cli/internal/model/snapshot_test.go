// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/project"
)

func TestRestoringAFileLeavesTheOpenReaderOnTheSavedText(t *testing.T) {
	const old = "clusters: {}\n"
	const saved = "clusters: {ci: {}}\n"
	root := t.TempDir()
	path := filepath.Join(root, project.File)
	writeFile(t, root, project.File, old)
	before, err := keep(root, []string{path})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, project.File, saved)
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	if err := before.restore(); err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(reader); err != nil || string(got) != saved {
		t.Errorf("the open reader got %q, %v, want %q", got, err, saved)
	}
	if got := textOf(t, root, project.File); got != old {
		t.Errorf("the restored file holds %q, want %q", got, old)
	}
}
