// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

func TestSysfsReadsWhichNamespacesOfTheUserAreLinked(t *testing.T) {
	root := t.TempDir()
	for name, owner := range map[string]protocol.LinkOwner{
		"a8s0": {UID: 1000, Namespace: "dev", NetNS: 7},
		"a8s1": {UID: 1001, Namespace: "ops", NetNS: 8},
		"a8s2": {UID: 10000, Namespace: "ci", NetNS: 9},
		"eth0": {UID: 1000, Namespace: "lab", NetNS: 10},
	} {
		if err := os.Mkdir(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name, "ifalias"), []byte(owner.Alias()+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for namespace, want := range map[string]bool{"dev": true, "ops": false, "ci": false, "lab": false, "de": false} {
		if got, err := (Sysfs{Root: root, UID: 1000}).Linked(namespace); err != nil || got != want {
			t.Errorf("%s: %v, %v; want %v", namespace, got, err, want)
		}
	}
}
