// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import "testing"

func TestParseHostIdentityKeepsTheProviderIDAsWritten(t *testing.T) {
	for id, want := range map[string]struct{ tag, value string }{
		`"0101"`: {"!!str", "0101"}, "0101": {"!!int", "0101"}, "0109": {"!!float", "0109"},
		"!!str 101": {"!!str", "101"}, `""`: {"!!str", ""},
	} {
		h, err := ParseHostIdentity("a", []byte("name: a\nregion: fsn1.hetzner\naddress: 192.0.2.1\nprovider_id: "+id+"\n"))
		if err != nil || h.Name != "a" || h.Region != "fsn1.hetzner" || h.Address != "192.0.2.1" || h.ProviderID.Tag != want.tag || h.ProviderID.Value != want.value {
			t.Errorf("%s: %+v, %v", id, h, err)
		}
	}
}

func TestParseHostIdentityRefusesAnInvalidIdentity(t *testing.T) {
	const path = "topology/hosts/a.yaml"
	for name, tc := range map[string]struct{ raw, want string }{
		"no region":        {"name: a\naddress: 192.0.2.1\n", path + ":\n  - at '': missing property 'region'"},
		"address":          {"name: a\nregion: r\naddress: nowhere\n", path + ":\n  - at '/address': invalid ipv4 format"},
		"name":             {"name: A\nregion: r\naddress: 192.0.2.1\n", path + ": name is A, but the file is a.yaml: correct the one that is wrong"},
		"null provider ID": {"name: a\nregion: r\naddress: 192.0.2.1\nprovider_id:\n", path + ":\n  - at '/provider_id': expected integer or string"},
		"binary ID":        {"name: a\nregion: r\naddress: 192.0.2.1\nprovider_id: !!binary MTAx\n", path + ": line 4: a value has a tag such as !!binary: write it as plain text"},
		"another's name":   {"name: b\nregion: r\naddress: 192.0.2.1\n", path + ": name is b, but the file is a.yaml: correct the one that is wrong"},
		"not YAML":         {"name: [", path + ": invalid YAML near line 2"},
		"empty":            {"", path + ":\n  - at '': expected object"},
		"two documents":    {"name: a\n---\nname: a\n", path + ": expected one YAML document"},
	} {
		if _, err := ParseHostIdentity("a", []byte(tc.raw)); err == nil || err.Error() != tc.want {
			t.Errorf("%s: got %v, want %s", name, err, tc.want)
		}
	}
}

func TestParseHostIdentityLeavesTheRestOfTheFileToValidate(t *testing.T) {
	if h, err := ParseHostIdentity("a", []byte("name: a\nregion: r\naddress: 192.0.2.1\nhardware: none\n")); err != nil || !h.ProviderID.IsZero() {
		t.Errorf("%+v, %v", h, err)
	}
}
