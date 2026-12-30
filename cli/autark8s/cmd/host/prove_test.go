// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"bytes"
	"fmt"
	"testing"
)

func TestTheMirrorCommandsJudgeTheAddressAndTheStorageAndWarnOfTheRest(t *testing.T) {
	const name = "topology/hosts/host-1.yaml"
	for what, c := range map[string]struct {
		change        []string
		warning, says string
	}{
		"nothing wrong":     {},
		"a misspelt region": {[]string{"region:", "regoin:"}, fmt.Sprintf(hostFileWarning, "host-1"), ""},
		"no address":        {[]string{"address: 198.51.100.10", "address: host-1.example.com"}, "", name + ":\n  - at '/address': invalid ipv4 format"},
		"a missing size":    {[]string{"boot_gib: 1, ", ""}, "", name + ":\n  - at '/storage/system': missing property 'boot_gib'"},
	} {
		root, _ := pullProject(t, c.change...)
		var warnings bytes.Buffer
		err := checkDrives(root, "host-1", &warnings)
		if (err == nil) != (c.says == "") || err != nil && err.Error() != c.says {
			t.Errorf("%s: got %v, want %s", what, err, c.says)
		}
		if warnings.String() != c.warning {
			t.Errorf("%s: warned %q, want %q", what, warnings.String(), c.warning)
		}
	}
}
