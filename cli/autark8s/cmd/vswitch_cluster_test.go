// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAVSwitchClusterCommandWarnsBeforeItSavesAndReports(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "topology", "vswitches", "ingress.yaml")
	writeFile(t, filepath.Join(root, "autark8s.yaml"), "{}\n")
	writeFile(t, file, "name: ingress\nvlan: 12\nclusters:\n  ci: {addresses: []}\n")

	out, err := run(t, "--project", root, "vswitch", "cluster", "remove", "ingress", "ci")

	want := "warning: this command does not use what is wrong in topology/vswitches/ingress.yaml: run `autark8s check`\n" +
		"changed topology/vswitches/ingress.yaml\n"
	if err != nil || !strings.HasPrefix(out, want) {
		t.Errorf("%v, printed:\n%s\nwant it to start:\n%s", err, out, want)
	}
	left, err := os.ReadFile(file)
	if err != nil || strings.Contains(string(left), "ci:") {
		t.Errorf("the file still lists ci: %v\n%s", err, left)
	}
}
