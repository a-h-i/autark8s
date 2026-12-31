// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestDNSZoneAddWithAParentSaysWhatStopsTheDriverCheck(t *testing.T) {
	root := zoneProject(t, "zones", "main")
	writeFile(t, filepath.Join(root, "autark8s.yaml"), strings.ReplaceAll(projectFile(t, root), "driver: fake", "driver: absent"))
	_, err := run(t, "--project", root, "dns", "zone", "add", "apps.example.com", "--parent", "example.com", "--apply")
	if err == nil {
		t.Fatal("accepted")
	}
	contains(t, err.Error(), "autark8s-dns-absent is not installed")
	if strings.Contains(err.Error(), "--parent") {
		t.Errorf("the parent is blamed: %v", err)
	}
}
