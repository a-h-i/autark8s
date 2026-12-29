// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"slices"
	"testing"
)

const grammar = "lower-case letters, digits and dashes, starting with a letter"

func TestALookupRefusesABadNameBeforeItReadsTheFile(t *testing.T) {
	for _, written := range []bool{false, true} {
		root := t.TempDir()
		if written {
			write(t, ClusterFile(root, "Ci"), "name: [")
			write(t, HostFile(root, "ci_1"), "name: [")
		}
		if _, err := ReadCluster(root, "Ci"); err == nil || err.Error() != `"Ci" is not a cluster's name: `+grammar {
			t.Errorf("cluster, written %t: %v", written, err)
		}
		if _, err := ReadHost(root, "ci_1"); err == nil || err.Error() != `"ci_1" is not a host's name: `+grammar {
			t.Errorf("host, written %t: %v", written, err)
		}
		if _, err := ReadHostAddress(root, "1ci"); err == nil || err.Error() != `"1ci" is not a host's name: `+grammar {
			t.Errorf("host address, written %t: %v", written, err)
		}
	}
}

func TestALookupRefusesAFileThatSaysAnotherName(t *testing.T) {
	root := t.TempDir()
	write(t, ClusterFile(root, "ci"), "name: other\n")
	write(t, HostFile(root, "atlas"), "name: other\naddress: 192.0.2.1\n")
	if _, err := ReadCluster(root, "ci"); err == nil || err.Error() != "topology/clusters/ci.yaml: name is other, but the file is ci.yaml: correct the one that is wrong" {
		t.Errorf("cluster: %v", err)
	}
	if _, err := ReadHost(root, "atlas"); err == nil || err.Error() != "topology/hosts/atlas.yaml: name is other, but the file is atlas.yaml: correct the one that is wrong" {
		t.Errorf("host: %v", err)
	}
}

// Scenario 3: a wrong name is told alone, before anything else in the file.
func TestParseHostIdentityTellsAWrongNameAlone(t *testing.T) {
	const raw = "name: Atlas\nregoin: fsn1.hetzner\naddress: 192.0.2.1\n"
	const want = "topology/hosts/atlas.yaml: name is Atlas, but the file is atlas.yaml: correct the one that is wrong"
	if _, err := ParseHostIdentity("atlas", []byte(raw)); err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

func TestAQuestionAboutEveryFileRefusesAWrongName(t *testing.T) {
	for name, tc := range map[string]struct{ file, raw, want string }{
		"a bad name":   {"Ci", "name: Ci\nid: 2\n", `"Ci" is not a cluster's name: ` + grammar},
		"another name": {"prod", "name: other\nid: 2\n", "topology/clusters/prod.yaml: name is other, but the file is prod.yaml: correct the one that is wrong"},
	} {
		root := t.TempDir()
		write(t, ClusterFile(root, "ci"), "name: ci\nid: 1\n")
		write(t, ClusterFile(root, tc.file), tc.raw)
		if _, err := ClusterIDs(root); err == nil || err.Error() != tc.want {
			t.Errorf("%s: got %v, want %s", name, err, tc.want)
		}
	}
	for name, tc := range map[string]struct{ file, raw, want string }{
		"a bad name":   {"Old", "name: Old\n", `"Old" is not a vSwitch's name: ` + grammar},
		"another name": {"old", "name: other\n", "topology/vswitches/old.yaml: name is other, but the file is old.yaml: correct the one that is wrong"},
	} {
		root := t.TempDir()
		write(t, VSwitchFile(root, "blue"), "name: blue\n")
		write(t, VSwitchFile(root, tc.file), tc.raw)
		if _, err := VSwitches(root); err == nil || err.Error() != tc.want {
			t.Errorf("%s: got %v, want %s", name, err, tc.want)
		}
	}
}

func TestListingAFolderGoesOnPastAWrongName(t *testing.T) {
	root := t.TempDir()
	write(t, HostFile(root, "Atlas"), "name: Atlas\n")
	write(t, HostFile(root, "borealis"), "name: other\n")
	write(t, ClusterFile(root, "Ci"), "name: Ci\n")
	write(t, ClusterFile(root, "prod"), "name: other\n")
	hosts, err := Hosts(root)
	if err != nil || !slices.Equal(hosts, []string{"Atlas", "borealis"}) {
		t.Errorf("hosts %q, %v", hosts, err)
	}
	clusters, err := Clusters(root)
	if err != nil || !slices.Equal(clusters, []string{"Ci", "prod"}) {
		t.Errorf("clusters %q, %v", clusters, err)
	}
}
