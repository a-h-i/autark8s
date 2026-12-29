// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/project"
)

func TestASwitchSyncTellsAClustersWrongNameBeforeItsHosts(t *testing.T) {
	root := t.TempDir()
	for path, raw := range map[string]string{
		"topology/vswitches/blue.yaml": "name: blue\nvlan: 4000\nsubnets: []\nclusters:\n  ci: { addresses: [] }\n",
		"topology/clusters/ci.yaml":    "name: other\nhosts: wrong\n",
	} {
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	d, err := project.ReadSwitch(root, "blue")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	_, err = switchInputs{}.desired(root, d, nil)
	if want := "topology/clusters/ci.yaml: name is other, but the file is ci.yaml: correct the one that is wrong"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}
