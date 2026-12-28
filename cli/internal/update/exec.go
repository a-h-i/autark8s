// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// exec.go runs the commands Run starts: mise lock, mise install and mise run ansible-deps.

package update

import (
	"os"

	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// ExecEnv is Exec with env added to the environment.
func ExecEnv(dir string, env []string, name string, args ...string) error {
	cmd := tool.Attached(name, args...)
	cmd.Dir, cmd.Env = dir, append(os.Environ(), env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// Exec runs a command in dir with the terminal's output.
func Exec(dir, name string, args ...string) error {
	cmd := tool.Attached(name, args...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}
