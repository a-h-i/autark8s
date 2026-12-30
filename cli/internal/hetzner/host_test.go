// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func TestStatusRefusesANameThatIsNotOnePathElement(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(topology.HostsDir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", ".", "..", "/"} {
		// Not YAML: reading the file fails before any call to Robot.
		if err := os.WriteFile(topology.HostFile(root, name), []byte("["), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := Status(t.Context(), root, name, true, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "is not a host's name") {
			t.Errorf("%q: got %v", name, err)
		}
	}
}
