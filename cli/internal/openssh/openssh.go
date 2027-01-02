// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package openssh runs the platform's direct ssh calls.
package openssh

import (
	"errors"
	"os/exec"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// unshared turns off connection sharing: a shared session skips the call's own host key check.
var unshared = []string{"-o", "ControlMaster=no", "-o", "ControlPath=none"}

// Options returns options behind the ones that turn connection sharing off.
func Options(options ...string) []string {
	return append(append([]string{}, unshared...), options...)
}

// Output gives ssh's pipes a second to drain after it exits, even if a proxy holds them open.
func Output(ssh tool.Cmd) ([]byte, error) {
	ssh.WaitDelay = time.Second
	out, err := ssh.Output()
	if errors.Is(err, exec.ErrWaitDelay) {
		return out, nil
	}
	return out, err
}
