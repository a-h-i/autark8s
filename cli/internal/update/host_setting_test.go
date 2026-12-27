// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAHostFileWithCarriageReturnsAloneIsRefusedAndStays(t *testing.T) {
	t.Parallel()
	const file, before = "topology/hosts/a.yaml", "#lock_memory\r\"lock_memory\": true\r"
	root := t.TempDir()
	writeProjectFile(t, root, file, before)
	_, err := RenameHostSetting{From: "lock_memory", To: "preallocate_memory"}.Apply(Env{Root: root})
	if err == nil || !strings.Contains(err.Error(), "line 2 is not in the file") {
		t.Errorf("got %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(root, file)); err != nil || string(got) != before {
		t.Errorf("the file became %q, %v", got, err)
	}
}
