// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tooltest

import (
	"os"
	"path/filepath"
	"testing"
)

// RuntimeDirStubs are the programs that, first on PATH, have XDG_RUNTIME_DIR read as in memory on Linux and macOS.
var RuntimeDirStubs = map[string]string{
	// Linux asks findmnt for the filesystem.
	"findmnt": "#!/bin/sh\necho tmpfs\n",
	// macOS asks df and hdiutil whether the folder is on a RAM disk.
	"df":      "#!/bin/sh\nprintf 'Filesystem\\n/dev/disk9\\n'\n",
	"hdiutil": "#!/bin/sh\nprintf 'image-path : ram://1\\n/dev/disk9\\n'\n",
}

// RuntimeDir stands in for the runtime folder for one test: it puts RuntimeDirStubs first on PATH, sets XDG_RUNTIME_DIR
// to a new folder, and returns it.
func RuntimeDir(t *testing.T) string {
	t.Helper()
	bin, dir := t.TempDir(), t.TempDir()
	for name, script := range RuntimeDirStubs {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("XDG_RUNTIME_DIR", dir)
	return dir
}
