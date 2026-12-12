// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSysfsReadsWhoseNetworkABridgeIs(t *testing.T) {
	root := t.TempDir()
	links := map[string]string{
		"a8s1": "autark8s-dev network uid=1000\n",
		"a8s2": "autark8s-dev network uid=10000\n",
		"a8s3": "\n",
	}
	for name, alias := range links {
		if err := os.Mkdir(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name, "ifalias"), []byte(alias), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"a8s4/bridge", "a8s4/brif", "a8s5/bridge", "a8s5/brif/tap"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"a8s4", "a8s5"} {
		if err := os.WriteFile(filepath.Join(root, name, "ifalias"), []byte("\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sysfs := Sysfs{Root: root, UID: 1000}
	want := map[int]Bridge{0: BridgeMissing, 1: BridgeMine, 2: BridgeOther, 3: BridgeOther, 4: BridgeLeftover, 5: BridgeOther}
	for network, want := range want {
		if got, err := sysfs.Bridge(network); err != nil || got != want {
			t.Errorf("network %d: %v, %v; want %v", network, got, err, want)
		}
	}
}
