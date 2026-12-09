// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// exec.go runs the commands Run starts: mise lock, mise install and mise run ansible-deps.

package update

import (
	"os"
	"os/exec"
)

// Exec runs a command in dir with the terminal's output.
func Exec(dir, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}
