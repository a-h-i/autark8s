// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package opensshtest stands in for ssh and the operator's proxy.
package opensshtest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// Proxy leaves stderr open after ssh exits and checks that the caller returned while the proxy was alive.
func Proxy(t *testing.T, script string) {
	t.Helper()
	alive := filepath.Join(t.TempDir(), "alive")
	t.Setenv("PROXY_ALIVE", alive)
	tooltest.Stub(t, "ssh", `: >"$PROXY_ALIVE"
(sleep 6; rm -f "$PROXY_ALIVE") >/dev/null &
`+script)
	t.Cleanup(func() {
		if _, err := os.Stat(alive); err != nil {
			t.Error("ssh did not run or the caller waited for its proxy")
		}
	})
}
