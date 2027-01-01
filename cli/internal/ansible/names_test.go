// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ansible

import (
	"path/filepath"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/model"
)

func TestTheInventoryRefusesAWrongNameAlone(t *testing.T) {
	for line, want := range map[string]string{
		"name: Atlas\n": "topology/hosts/atlas.yaml: name is Atlas, but the file is atlas.yaml: correct the one that is wrong",
		"":              "topology/hosts/atlas.yaml: it has no name, and the file is atlas.yaml: add name: atlas",
	} {
		root := t.TempDir()
		write(t, filepath.Join(root, "autark8s.yaml"), "", 0600)
		write(t, filepath.Join(root, "topology/hosts/atlas.yaml"), line+"regoin: fsn1\n", 0600)
		if _, err := inventory(model.Open(root), []string{"atlas"}, false); err == nil || err.Error() != want {
			t.Errorf("%q: got %v, want %s", line, err, want)
		}
	}
}
