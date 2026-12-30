// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package textfile reads the text files of a project that autark8s rewrites.
package textfile

import (
	"bytes"
	"os"
)

// Read is the text of the file at path, for a rewrite, with each CRLF as LF.
func Read(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	return bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")), err
}
