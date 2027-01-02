// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package opensshtest stands in for ssh and the operator's proxy.
package opensshtest

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// Proxy leaves stderr open after ssh exits and checks that the caller returned while the proxy was alive.
func Proxy(t *testing.T, script string) {
	t.Helper()
	stop := filepath.Join(t.TempDir(), "stop")
	t.Setenv("PROXY_STOP", stop)
	tooltest.Stub(t, "ssh", `mkfifo "$PROXY_STOP" || exit 1
exec 3<>"$PROXY_STOP"
bash -c 'read -r -t 30 <&3' >/dev/null &
`+script)
	t.Cleanup(func() {
		// A nonblocking write open fails if the proxy has already gone.
		pipe, err := os.OpenFile(stop, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			t.Fatalf("ssh did not run or the caller waited for its proxy: %v", err)
		}
		defer pipe.Close()
		if _, err := pipe.WriteString("\n"); err != nil {
			t.Error(err)
		}
	})
}
