// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// projectWithClusters returns a project that has the clusters a and b.
func projectWithClusters(t *testing.T) string {
	t.Helper()
	root := projectWithHost(t)
	for _, name := range []string{"a", "b"} {
		c := goodCluster()
		c.Name = name
		if _, err := addTopology(root, c); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// vswitchFile is what the tests read back from a written vSwitch file.
type vswitchFile struct {
	Name     string               `yaml:"name"`
	VLAN     int                  `yaml:"vlan"`
	Clusters map[string]yaml.Node `yaml:"clusters"`
}

func readVSwitch(t *testing.T, path string) vswitchFile {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file vswitchFile
	if err := yaml.Unmarshal(raw, &file); err != nil {
		t.Fatalf("not YAML: %v\n%s", err, raw)
	}
	return file
}

func TestAddVSwitchListsItsClustersAndTakesTheLowestFreeVLAN(t *testing.T) {
	root := projectWithClusters(t)
	first, err := AddVSwitch(root, VSwitch{Name: "ingress", Clusters: []string{"a"}})
	if err != nil {
		t.Fatal(err)
	}
	second, err := AddVSwitch(root, VSwitch{Name: "storage", Clusters: []string{"b"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := readVSwitch(t, first); got.Name != "ingress" || got.VLAN != 4000 || len(got.Clusters) != 1 {
		t.Errorf("first: %+v", got)
	}
	if got := readVSwitch(t, second); got.VLAN != 4001 {
		t.Errorf("second took vlan %d, want 4001", got.VLAN)
	}
	if _, on := readVSwitch(t, second).Clusters["b"]; !on {
		t.Error("cluster b is not on the second vSwitch")
	}
}

func TestAddVSwitchWithoutClustersIsStillAMap(t *testing.T) {
	root := projectWithClusters(t)
	path, err := AddVSwitch(root, VSwitch{Name: "spare"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	var file struct {
		Clusters map[string]any `yaml:"clusters"`
	}
	if err := yaml.Unmarshal(raw, &file); err != nil || file.Clusters == nil {
		t.Errorf("clusters is not an empty map (%v):\n%s", err, raw)
	}
}

func TestAddVSwitchRefusesWhatWouldNotWork(t *testing.T) {
	for name, tc := range map[string]struct {
		vswitch VSwitch
		want    string
	}{
		"a cluster the project lacks":   {VSwitch{Name: "x", Clusters: []string{"c"}}, "the project has no cluster c"},
		"a cluster on another vSwitch":  {VSwitch{Name: "x", Clusters: []string{"a"}}, "cluster a is on vSwitch ingress already"},
		"a cluster named twice":         {VSwitch{Name: "x", Clusters: []string{"b", "b"}}, "cluster b is named twice"},
		"a cluster's name with a slash": {VSwitch{Name: "x", Clusters: []string{"../b"}}, `"../b" is not a cluster's name: lower-case letters, digits and dashes, starting with a letter`},
		"a VLAN another vSwitch has":    {VSwitch{Name: "x", VLAN: 4000}, "vlan 4000 is vSwitch ingress's"},
		"a VLAN below the range":        {VSwitch{Name: "x", VLAN: 100}, "vlan 100: must be 4000 to 4091"},
		"a name with a capital":         {VSwitch{Name: "X"}, `"X" is not a vSwitch's name: lower-case letters, digits and dashes, starting with a letter`},
	} {
		root := projectWithClusters(t)
		if _, err := AddVSwitch(root, VSwitch{Name: "ingress", Clusters: []string{"a"}}); err != nil {
			t.Fatal(err)
		}
		if _, err := AddVSwitch(root, tc.vswitch); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
		if entries, _ := os.ReadDir(filepath.Join(root, "topology", "vswitches")); len(entries) != 1 {
			t.Errorf("%s: wrote a file", name)
		}
	}
}

func TestAddVSwitchKeepsAnExistingFile(t *testing.T) {
	root := projectWithClusters(t)
	if _, err := AddVSwitch(root, VSwitch{Name: "ingress"}); err != nil {
		t.Fatal(err)
	}
	if _, err := AddVSwitch(root, VSwitch{Name: "ingress", VLAN: 4050}); !errors.Is(err, ErrExists) {
		t.Fatalf("got %v, want ErrExists", err)
	}
}

func TestAddVSwitchRefusesByTheFirstFileThatListsACluster(t *testing.T) {
	root := projectWithClusters(t)
	for file, text := range map[string]string{
		"aaa":     "name: aaa\nclusters: {}\n",
		"ingress": "name: ingress\nclusters: {b: {addresses: []}}\n",
		"zzz":     "name: zzz\nclusters: {a: {addresses: []}}\n",
	} {
		writeProjectFile(t, root, "topology/vswitches/"+file+".yaml", text)
	}
	_, err := AddVSwitch(root, VSwitch{Name: "green", Clusters: []string{"a", "b"}})
	if err == nil || err.Error() != "cluster b is on vSwitch ingress already" {
		t.Error(err)
	}
}
