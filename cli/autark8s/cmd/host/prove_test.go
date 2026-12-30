// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"fmt"
	"strings"
	"testing"
)

func TestTheMirrorCommandsJudgeTheAddressAndTheStorage(t *testing.T) {
	const name = "topology/hosts/host-1.yaml"
	for what, c := range map[string]struct {
		change []string
		says   string
	}{
		"no address":     {[]string{"address: 198.51.100.10", "address: host-1.example.com"}, name + ":\n  - at '/address': invalid ipv4 format"},
		"a missing size": {[]string{"boot_gib: 1, ", ""}, name + ":\n  - at '/storage/system': missing property 'boot_gib'"},
	} {
		root, _ := pullProject(t, c.change...)
		for _, command := range [][]string{{"prove", "mirror"}, {"replace-drive"}} {
			out, err := runHost(t, append(append([]string{"--project", root, "host"}, command...), "host-1")...)
			if err == nil || err.Error() != c.says || out != "" {
				t.Errorf("%v with %s: got %v, want %s\n%s", command, what, err, c.says, out)
			}
		}
	}
}

func TestProveMirrorWarnsOfAFaultItDoesNotUse(t *testing.T) {
	root, _ := pullProject(t, "region:", "regoin:")
	out, _ := runHost(t, "--project", root, "host", "prove", "mirror", "host-1")
	if strings.Count(out, "warning:") != 1 || !strings.HasPrefix(out, fmt.Sprintf(hostFileWarning, "host-1")) {
		t.Errorf("got %s", out)
	}
}

// Its play judges the whole topology and refuses the fault, so a warning that nothing uses it would be wrong.
func TestReplaceDriveDoesNotWarnOfAFaultItsPlayRefuses(t *testing.T) {
	root, _ := pullProject(t, "region:", "regoin:")
	out, err := runHost(t, "--project", root, "host", "replace-drive", "host-1")
	if err == nil || !strings.Contains(err.Error(), "regoin") || strings.Contains(out, "warning:") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestReplaceDriveRefusesAFaultOfItsPlayBeforeItAsksTheHost(t *testing.T) {
	root, _ := pullProject(t)
	write(t, root+"/topology/hosts/host-2.yaml", "name: host-2\n", 0o644)
	_, err := runHost(t, "--project", root, "host", "replace-drive", "host-1", "--old", "ata-A", "--apply")
	if err == nil || !strings.HasPrefix(err.Error(), "inventory: topology/hosts/host-2.yaml:") {
		t.Errorf("%v", err)
	}
}
