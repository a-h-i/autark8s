// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ansible

import (
	"path/filepath"
	"testing"
)

func TestTheInventoryRefusesAWrongNameAlone(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "autark8s.yaml"), "", 0600)
	write(t, filepath.Join(root, "topology/hosts/atlas.yaml"), "name: Atlas\nregoin: fsn1\n", 0600)
	_, err := inventory(root, []string{"atlas"})
	if want := "topology/hosts/atlas.yaml: name is Atlas, but the file is atlas.yaml: correct the one that is wrong"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}
