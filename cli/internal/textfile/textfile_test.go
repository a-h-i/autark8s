// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package textfile_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/textfile"
)

func TestReadGivesEachCRLFAsLFAndKeepsTheRest(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(path, []byte("a\r\n\r\nb\nc\rd\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := textfile.Read(path); err != nil || string(got) != "a\n\nb\nc\rd\n" {
		t.Errorf("%q, %v", got, err)
	}
	if _, err := textfile.Read(path + ".gone"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing file: %v", err)
	}
}
