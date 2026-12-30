// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"errors"
	"os"
	"strings"
	"testing"
)

const hostRel = "topology/hosts/atlas.yaml"

func TestHostPartsGivesTheServerNumberAFileRecords(t *testing.T) {
	const (
		invalid = "atlas: provider_id must be a positive decimal server number"
		tagged  = hostRel + ": line 4: a value has a tag such as !!binary: write it as plain text"
	)
	for _, tc := range []struct {
		name, region, id string
		want             int
		refusal          string
	}{
		{"none", "fsn1.hetzner", "", 0, ""},
		{"a number", "fsn1.hetzner", "provider_id: 101", 101, ""},
		{"quoted", "fsn1.hetzner", `provider_id: "101"`, 101, ""},
		{"leading zero", "fsn1.hetzner", `provider_id: "0101"`, 101, ""},
		{"leading zero, not quoted", "fsn1.hetzner", "provider_id: 0101", 101, ""},
		{"empty", "fsn1.hetzner", `provider_id: ""`, 0, invalid},
		{"zero", "fsn1.hetzner", "provider_id: 0", 0, invalid},
		{"negative", "fsn1.hetzner", "provider_id: -1", 0, invalid},
		{"signed", "fsn1.hetzner", `provider_id: "+101"`, 0, invalid},
		{"text", "fsn1.hetzner", "provider_id: server", 0, invalid},
		{"explicit string", "fsn1.hetzner", "provider_id: !!str 101", 101, ""},
		{"not an octal, read as a float", "fsn1.hetzner", "provider_id: 0109", 0, invalid},
		{"explicit float", "fsn1.hetzner", "provider_id: !!float 101", 0, invalid},
		{"binary", "fsn1.hetzner", "provider_id: !!binary MTAx", 0, tagged},
		{"custom tag", "fsn1.hetzner", "provider_id: !custom 101", 0, tagged},
		{"another provider's text", "home.lan", "provider_id: server", 0, ""},
		{"another provider's number", "home.lan", "provider_id: 101", 101, ""},
	} {
		raw := []byte("name: atlas\nregion: " + tc.region + "\naddress: 198.51.100.10\n" + tc.id + "\n")
		h, err := HostParts(hostRel, raw, "region", "address", "provider_id")
		if tc.refusal != "" {
			if err == nil || err.Error() != tc.refusal {
				t.Errorf("%s: got %v, want %s", tc.name, err, tc.refusal)
			}
			continue
		}
		if err != nil || h.Name != "atlas" || h.Region != tc.region || h.Address != "198.51.100.10" || h.ServerNumber != tc.want {
			t.Errorf("%s: got %+v, %v, want the server %d", tc.name, h, err, tc.want)
		}
	}
}

func TestHostPartsRefusesAFaultInAFieldItIsGiven(t *testing.T) {
	for name, tc := range map[string]struct{ raw, want string }{
		"no region":        {"name: atlas\naddress: 192.0.2.1\n", hostRel + ":\n  - at '': missing property 'region'"},
		"address":          {"name: atlas\nregion: r\naddress: nowhere\n", hostRel + ":\n  - at '/address': invalid ipv4 format"},
		"null provider ID": {"name: atlas\nregion: r\naddress: 192.0.2.1\nprovider_id:\n", hostRel + ":\n  - at '/provider_id': expected integer or string"},
		"another's name":   {"name: b\nregion: r\naddress: 192.0.2.1\n", hostRel + ": name is b, but the file is atlas.yaml: correct the one that is wrong"},
		"not YAML":         {"name: [", hostRel + ": invalid YAML near line 2"},
		"empty":            {"", hostRel + ":\n  - at '': expected object"},
		"two documents":    {"name: atlas\n---\nname: atlas\n", hostRel + ": expected one YAML document"},
	} {
		if _, err := HostParts(hostRel, []byte(tc.raw), "region", "address", "provider_id"); err == nil || err.Error() != tc.want {
			t.Errorf("%s: got %v, want %s", name, err, tc.want)
		}
	}
}

// Every fault is either in a field that is given, or in the others, and never in both.
func TestAHostsFaultIsInTheGivenFieldsOrInTheOthers(t *testing.T) {
	const sound = "name: atlas\nregion: fsn1.hetzner\naddress: 192.0.2.1\nlibvirt_uri: qemu:///system\nreserve_mib: 1\ncpus: { exclusive: [], shared: [0] }\nhardware: { memory_mib: 1 }\n"
	for name, tc := range map[string]struct {
		old, new, given string
		inGiven         bool
	}{
		"none":                            {"", "", "address", false},
		"the field":                       {"192.0.2.1", "nowhere", "address", true},
		"another field":                   {"shared: [0]", "shared: []", "address", false},
		"a field that is missing":         {"cpus:", "cpux:", "cpus", true},
		"another field that is missing":   {"libvirt_uri: qemu:///system\n", "", "cpus", false},
		"an unknown field":                {"name: atlas\n", "name: atlas\nspare: 1\n", "address", false},
		"a server number that is given":   {"name: atlas\n", "name: atlas\nprovider_id: x\n", "provider_id", true},
		"a server number that is another": {"name: atlas\n", "name: atlas\nprovider_id: x\n", "address", false},
	} {
		raw := []byte(strings.Replace(sound, tc.old, tc.new, 1))
		_, given := HostParts(hostRel, raw, tc.given)
		others := CheckOtherHostParts(hostRel, raw, tc.given)
		if (given != nil) != tc.inGiven {
			t.Errorf("%s: the given fields: %v", name, given)
		}
		// A misspelt field is also an unknown one.
		if want := name != "none" && !tc.inGiven || strings.Contains(string(raw), "cpux"); (others != nil) != want {
			t.Errorf("%s: the other fields: %v", name, others)
		}
	}
}

func TestHostsFailsOnAFolderItCantRead(t *testing.T) {
	root := t.TempDir()
	if names, err := Hosts(root); err != nil || len(names) != 0 {
		t.Errorf("without the folder: %v, %v", names, err)
	}
	write(t, HostsDir(root), "a file\n")
	if names, err := Hosts(root); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Errorf("got %v, %v", names, err)
	}
}
