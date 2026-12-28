// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tooltest

// RuntimeDirStubs are the programs that, first on PATH, have XDG_RUNTIME_DIR read as in memory on Linux and macOS.
var RuntimeDirStubs = map[string]string{
	// Linux asks findmnt for the filesystem.
	"findmnt": "#!/bin/sh\necho tmpfs\n",
	// macOS asks df and hdiutil whether the folder is on a RAM disk.
	"df":      "#!/bin/sh\nprintf 'Filesystem\\n/dev/disk9\\n'\n",
	"hdiutil": "#!/bin/sh\nprintf 'image-path : ram://1\\n/dev/disk9\\n'\n",
}
