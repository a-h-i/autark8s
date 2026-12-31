// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package model

import (
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func subnet(ip, gateway string) topology.Subnet {
	mask := 29
	return topology.Subnet{IP: ip, Mask: &mask, Gateway: gateway}
}

// taken takes the vSwitch from the project at root.
func taken(t *testing.T, root, name string) *VSwitch {
	t.Helper()
	v, err := Open(root).VSwitch(name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(v.Close)
	return v
}

// data is the file's content as data.
func data(t *testing.T, root, name string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := yaml.Unmarshal([]byte(switchText(t, root, name)), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestANetworkKeepsTheOrderOfTheSubnetsItHasAndBindsTheID(t *testing.T) {
	// The unknown field: the refresh is a repair.
	root := switchProject(t, map[string]string{"blue": "name: blue\nsubnet: typo\nvlan: 4000\nsubnets:\n" +
		"  - { ip: 192.0.2.0, mask: 29, gateway: 192.0.2.1 }\n  - { ip: 192.0.2.8, mask: 29, gateway: 192.0.2.9 }\nclusters: {}\n"})
	v := taken(t, root, "blue")
	change, err := v.SetNetwork(4012, []topology.Subnet{subnet("198.51.100.0", "198.51.100.1"), subnet("192.0.2.8", "192.0.2.10")})
	if err != nil {
		t.Fatal(err)
	}
	if want := []MovedTable{{"192.0.2.8/29", 211, 210}}; !change.Changed() || !slices.Equal(change.Moved, want) {
		t.Errorf("%+v", change)
	}
	if err := errors.Join(v.SetID(42), v.Save()); err != nil {
		t.Fatal(err)
	}
	got := data(t, root, "blue")
	want := map[string]any{"name": "blue", "subnet": "typo", "vlan": 4012, "provider_id": 42, "clusters": map[string]any{}, "subnets": []any{
		map[string]any{"ip": "192.0.2.8", "mask": 29, "gateway": "192.0.2.10"},
		map[string]any{"ip": "198.51.100.0", "mask": 29, "gateway": "198.51.100.1"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
}

func TestAGatewayChangedAloneIsWritten(t *testing.T) {
	root := switchProject(t, map[string]string{"blue": "name: blue\nvlan: 4000\nsubnets:\n  - { ip: 192.0.2.0, mask: 29, gateway: 192.0.2.1 }\nclusters: {}\n"})
	v := taken(t, root, "blue")
	change, err := v.SetNetwork(4000, []topology.Subnet{subnet("192.0.2.0", "192.0.2.6")})
	if err != nil || !change.Changed() {
		t.Fatalf("%+v, %v", change, err)
	}
	if err := v.Save(); err != nil {
		t.Fatal(err)
	}
	want := []any{map[string]any{"ip": "192.0.2.0", "mask": 29, "gateway": "192.0.2.6"}}
	if got := data(t, root, "blue")["subnets"]; !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
}

func TestAnIPv6SubnetTakesNoRoutingTable(t *testing.T) {
	root := switchProject(t, map[string]string{"blue": "name: blue\nvlan: 4000\nsubnets:\n" +
		"  - { ip: \"2001:db8::\", mask: 64, gateway: \"2001:db8::1\" }\n  - { ip: 192.0.2.0, mask: 29, gateway: 192.0.2.1 }\nclusters: {}\n"})
	change, err := taken(t, root, "blue").SetNetwork(4000, []topology.Subnet{subnet("192.0.2.0", "192.0.2.1")})
	if err != nil || !change.Changed() || len(change.Moved) != 0 {
		t.Errorf("%+v, %v", change, err)
	}
}

func TestAnEmptiedListOfSubnetsBesideACommentReadsBack(t *testing.T) {
	root := switchProject(t, map[string]string{"blue": "name: blue\nvlan: 4000\nsubnets: # routes\n  - { ip: 192.0.2.0, mask: 29, gateway: 192.0.2.1 }\nclusters: {}\n"})
	v := taken(t, root, "blue")
	if _, err := v.SetNetwork(4000, nil); err != nil {
		t.Fatal(err)
	}
	if err := v.Save(); err != nil {
		t.Fatal(err)
	}
	if got := data(t, root, "blue")["subnets"]; !reflect.DeepEqual(got, []any{}) {
		t.Errorf("%v", got)
	}
}

func TestANetworkIsNotSetWhileAnAddressRuleBreaks(t *testing.T) {
	const head = "name: blue\nvlan: 4000\nsubnets:\n  - { ip: 192.0.2.0, mask: 29, gateway: 192.0.2.1 }\nclusters:\n  ci: { addresses: [{ ip: "
	for want, c := range map[string]struct {
		block  string
		routed topology.Subnet
	}{
		"192.0.2.3/32 is outside the vSwitch's subnets":                    {"192.0.2.3", subnet("198.51.100.0", "198.51.100.1")},
		"gateway 192.0.9.1 is outside its subnet 192.0.2.0/29":             {"192.0.2.3", subnet("192.0.2.0", "192.0.9.1")},
		"192.0.2.1 is the gateway of 192.0.2.0/29: choose another address": {"192.0.2.1", subnet("192.0.2.0", "192.0.2.1")},
	} {
		raw := head + c.block + ", prefix: 32 }] }\n"
		root := switchProject(t, map[string]string{"blue": raw})

		_, err := taken(t, root, "blue").SetNetwork(4001, []topology.Subnet{c.routed})

		if err == nil || err.Error() != want {
			t.Errorf("%v, want %q", err, want)
		}
		if got := switchText(t, root, "blue"); got != raw {
			t.Errorf("a refusal wrote the file:\n%s", got)
		}
	}
}

func TestARepeatedSubnetStillMovesTheTablesAfterIt(t *testing.T) {
	const a = "  - { ip: 192.0.2.0, mask: 29, gateway: 192.0.2.1 }\n"
	const b = "  - { ip: 192.0.2.8, mask: 29, gateway: 192.0.2.9 }\n"
	root := switchProject(t, map[string]string{"blue": "name: blue\nvlan: 4000\nsubnets:\n" + a + a + b + "clusters: {}\n"})

	change, err := taken(t, root, "blue").SetNetwork(4000, []topology.Subnet{subnet("192.0.2.0", "192.0.2.1"), subnet("192.0.2.8", "192.0.2.9")})

	want := []MovedTable{{"192.0.2.0/29", 211, 210}, {"192.0.2.8/29", 212, 211}}
	if err != nil || !reflect.DeepEqual(change.Moved, want) {
		t.Errorf("%+v, %v, want %+v", change.Moved, err, want)
	}
}

func TestAnIDIsNeverReplaced(t *testing.T) {
	v := taken(t, switchProject(t, map[string]string{"ingress": ingressFile}), "ingress")
	if err := v.SetID(43); err == nil || err.Error() != "invalid binding 43 for ingress" {
		t.Error(err)
	}
}

func TestDeleteRemovesTheFileUnlessItChanged(t *testing.T) {
	for _, edited := range []bool{false, true} {
		root := switchProject(t, map[string]string{"blue": "name: blue\nvlan: 1\nclusters: {}\n"})
		v := taken(t, root, "blue")
		if edited {
			writeFile(t, root, "topology/vswitches/blue.yaml", "name: blue\n")
		}
		err := v.Delete()
		_, stat := os.Stat(topology.VSwitchFile(root, "blue"))
		if (err != nil) != edited || (stat == nil) != edited {
			t.Errorf("edited %v: %v, %v", edited, err, stat)
		}
	}
}

func TestEachPartIsReadWithItsOwnFaultsRefused(t *testing.T) {
	reads := map[string]func(*VSwitch) error{
		"provider_id": func(v *VSwitch) error { _, err := v.ID(); return err },
		"vlan":        func(v *VSwitch) error { _, err := v.VLAN(); return err },
	}
	for _, c := range []struct{ part, raw, want string }{
		{"vlan", "vlan: 4000", ""},
		{"vlan", "vlan: 4091", ""},
		{"vlan", "vlan: 3999", "vlan"},
		{"vlan", "vlan: 4092", "vlan"},
		{"vlan", "vlan: 4000.0", "write it as an integer"},
		{"vlan", "<<: {vlan: 4000}", "comes from a merge"},
		{"provider_id", "provider_id: 1e3", "write it as an integer"},
		{"provider_id", "<<: {provider_id: 7}", "comes from a merge"},
	} {
		v := taken(t, switchProject(t, map[string]string{"blue": "name: blue\nclusters: {}\n" + c.raw + "\n"}), "blue")
		err := reads[c.part](v)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v", c.raw, err)
		}
		if warned := v.project.Elsewhere() != ""; warned != (c.want != "") {
			t.Errorf("%s: warning %q", c.raw, v.project.Elsewhere())
		}
	}
}

func TestANewVSwitchListsItsClustersAndTakesTheLowestFreeVLAN(t *testing.T) {
	root := switchProject(t, nil)
	for _, c := range []struct {
		spec project.VSwitch
		vlan int
		on   int
	}{
		{project.VSwitch{Name: "ingress", Clusters: []string{"ci"}}, 4000, 1},
		{project.VSwitch{Name: "spare"}, 4001, 0},
	} {
		added, err := Open(root).AddVSwitch(c.spec)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := added.Save(); err != nil {
			t.Fatal(err)
		}
		got := data(t, root, c.spec.Name)
		clusters, isMap := got["clusters"].(map[string]any)
		if got["name"] != c.spec.Name || got["vlan"] != c.vlan || !isMap || len(clusters) != c.on {
			t.Errorf("%s: %v", c.spec.Name, got)
		}
	}
}

func TestANewVSwitchIsRefusedWithWhatWouldNotWork(t *testing.T) {
	for _, c := range []struct {
		spec project.VSwitch
		want string
	}{
		{project.VSwitch{Name: "x", Clusters: []string{"nope"}}, "the project has no cluster nope"},
		{project.VSwitch{Name: "x", Clusters: []string{"observability"}}, "cluster observability is on vSwitch storage already"},
		{project.VSwitch{Name: "x", Clusters: []string{"ci", "ci"}}, "cluster ci is named twice"},
		{project.VSwitch{Name: "x", Clusters: []string{"../ci"}}, `"../ci" is not a cluster's name`},
		{project.VSwitch{Name: "x", VLAN: 4001}, "vlan 4001 is vSwitch storage's"},
		{project.VSwitch{Name: "x", VLAN: 100}, "vlan 100: must be 4000 to 4091"},
		{project.VSwitch{Name: "X"}, `"X" is not a vSwitch's name`},
		{project.VSwitch{Name: "storage", ID: 9, VLAN: 4050}, "storage already exists"},
		{project.VSwitch{Name: "x", ID: 42, VLAN: 4050}, "provider_id 42 already belongs to ingress"},
	} {
		root := switchProject(t, map[string]string{"ingress": ingressFile, "storage": storageFile})
		if _, err := Open(root).AddVSwitch(c.spec); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.spec, err, c.want)
		}
	}
	root := switchProject(t, map[string]string{"storage": storageFile})
	added, err := Open(root).AddVSwitch(project.VSwitch{Name: "storage", VLAN: 4050})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := added.Save(); !errors.Is(err, project.ErrExists) || switchText(t, root, "storage") != storageFile {
		t.Errorf("an existing file: %v", err)
	}
}

func TestAVSwitchIsRefusedByAWrongName(t *testing.T) {
	root := switchProject(t, map[string]string{"blue": "name: red\nclusters: {}\n"})
	for name, want := range map[string]string{
		"Blue": `"Blue" is not a vSwitch's name`,
		"blue": "topology/vswitches/blue.yaml: name is red, but the file is blue.yaml",
	} {
		if _, err := Open(root).VSwitch(name); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestConflictsAreThoseOfOtherVSwitches(t *testing.T) {
	root := switchProject(t, map[string]string{"ingress": ingressFile, "storage": storageFile})
	v := taken(t, root, "ingress")
	for _, c := range []struct {
		id, vlan int
		want     string
	}{
		{42, 4000, ""},
		{42, 4001, "VLAN 4001 already belongs to storage"},
	} {
		err := v.CheckConflicts(c.id, c.vlan)
		if c.want == "" && err != nil || c.want != "" && (err == nil || err.Error() != c.want) {
			t.Errorf("%d %d: %v", c.id, c.vlan, err)
		}
	}
}

func TestAListedClusterThatIsOnAnotherVSwitchConflicts(t *testing.T) {
	root := switchProject(t, map[string]string{"ingress": ingressFile, "storage": storageFile + "  ci: { addresses: [] }\n"})
	err := taken(t, root, "ingress").CheckConflicts(42, 4000)
	if err == nil || err.Error() != "cluster ci already belongs to storage" {
		t.Errorf("%v", err)
	}
}

func TestAnEditAfterASaveIsRefused(t *testing.T) {
	root := switchProject(t, map[string]string{"blue": "name: blue\nvlan: 4000\nclusters: {}\n"})
	v := taken(t, root, "blue")
	if err := errors.Join(v.SetID(42), v.Save(), v.Check()); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, "topology/vswitches/blue.yaml", "name: blue\nvlan: 4000\nprovider_id: 42\nclusters: {ci: {addresses: []}}\n")
	if err := v.Check(); err == nil || !strings.Contains(err.Error(), "blue.yaml changed") {
		t.Error(err)
	}
}

func TestAnotherVSwitchEditedSinceTheConflictCheckIsRefused(t *testing.T) {
	root := switchProject(t, map[string]string{"ingress": ingressFile, "storage": storageFile})
	v := taken(t, root, "ingress")
	if err := errors.Join(v.CheckConflicts(42, 4000), v.Check()); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, "topology/vswitches/storage.yaml", storageFile+"provider_id: 42\n")
	if err := v.Check(); err == nil || !strings.Contains(err.Error(), "storage.yaml changed") {
		t.Error(err)
	}
	// A new check takes the file as it is now.
	if err := v.CheckConflicts(43, 4000); err != nil {
		t.Fatal(err)
	}
	if err := v.Check(); err != nil {
		t.Error(err)
	}
}

func TestAnIDConflictCheckNeedsOnlyTheOtherIDs(t *testing.T) {
	for other, readable := range map[string]bool{"provider_id: 43\nvlan: bad\n": true, "provider_id: bad\n": false} {
		root := switchProject(t, map[string]string{"blue": "name: blue\nclusters: {}\n", "green": "name: green\nclusters: {}\n" + other})
		v := taken(t, root, "blue")
		err := v.CheckConflicts(42, 0)
		if (err == nil) != readable || readable && !strings.Contains(v.project.Elsewhere(), "green.yaml") {
			t.Errorf("%q: %v, warning %q", other, err, v.project.Elsewhere())
		}
	}
}
