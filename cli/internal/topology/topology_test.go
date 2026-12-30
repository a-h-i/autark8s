// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/topology/topologytest"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadClusterGivesIDPoolsAndDataDisks(t *testing.T) {
	root := t.TempDir()
	write(t, ClusterFile(root, "a"), "name: a\nid: 3\nnode_pools:\n  workers:\n    nodes:\n      n1: {}\n  control:\n    nodes:\n      n2:\n        data_disks: { d: {} }\n")
	write(t, ClusterFile(root, "b"), "name: b\nid: 4\nnode_pools:\n  control:\n    nodes:\n      n1: {}\n")
	a, err := ReadCluster(root, "a")
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != 3 || !slices.Equal(a.Pools, []string{"control", "workers"}) || !a.HasDataDisks {
		t.Errorf("a: %+v", a)
	}
	if b, _ := ReadCluster(root, "b"); b.HasDataDisks {
		t.Errorf("b has no data disk: %+v", b)
	}
}

func TestReadClusterNamesTheMissingClusterAndFile(t *testing.T) {
	root := t.TempDir()
	_, err := ReadCluster(root, "none")
	if err == nil || !strings.Contains(err.Error(), "the project has no cluster none ("+ClusterFile(root, "none")+")") {
		t.Errorf("%v", err)
	}
}

func TestReadClusterRefusesAPathToAnotherFile(t *testing.T) {
	root := t.TempDir()
	write(t, HostFile(root, "a"), "name: a\n")
	write(t, ClusterFile(root, "c"), "name: c\n")
	write(t, ClusterFile(root, "."), "name: c\n")
	write(t, ClusterFile(root, ".."), "name: c\n")
	write(t, ClusterFile(root, "/"), "name: c\n")
	for _, name := range []string{"../hosts/a", "./c", "", ".", "..", "/", "//"} {
		if _, err := ReadCluster(root, name); err == nil || !strings.Contains(err.Error(), "is not a cluster's name") {
			t.Errorf("%q: got %v", name, err)
		}
	}
}

func TestReadHostRefusesANameThatIsNotOnePathElement(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"", ".", "..", "/"} {
		write(t, HostFile(root, name), "address: 192.0.2.1\n")
	}
	write(t, ClusterFile(root, "c"), "name: c\n")
	for _, name := range []string{"../clusters/c", "", ".", "..", "/"} {
		if _, err := ReadHostText(root, name); err == nil || !strings.Contains(err.Error(), "is not a host's name") {
			t.Errorf("%q: got %v", name, err)
		}
	}
}

func TestReadClusterNamesAFileThatIsNotYAML(t *testing.T) {
	root := t.TempDir()
	write(t, ClusterFile(root, "a"), "id: [")
	if _, err := ReadCluster(root, "a"); err == nil || !strings.Contains(err.Error(), ClusterFile(root, "a")) {
		t.Errorf("%v", err)
	}
}

func TestAHostGivesItsSortedVolumeGroups(t *testing.T) {
	text := topologytest.Host(t, "name: h\nstorage: { volume_groups: { vms: { on: a }, data: { on: b } } }\n")
	h, err := HostParts("topology/hosts/h.yaml", []byte(text), "storage")
	if err != nil || !slices.Equal(h.VolumeGroups, []string{"data", "vms"}) {
		t.Errorf("%+v, %v", h, err)
	}
}

func TestReadHostNamesTheFileAHostLacks(t *testing.T) {
	_, err := ReadHostText(t.TempDir(), "none")
	if want := "no host file for none: topology/hosts/none.yaml"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

func TestAHostGivesItsAddressAndTheCPUPools(t *testing.T) {
	h, err := HostParts("topology/hosts/h.yaml", []byte("name: h\naddress: 192.0.2.1\ncpus: { exclusive: [6, 7], shared: [0, 1] }\n"), "address", "cpus")
	if err != nil || h.Address != "192.0.2.1" || !slices.Equal(h.CPUs.Exclusive, []int{6, 7}) || !slices.Equal(h.CPUs.Shared, []int{0, 1}) {
		t.Errorf("%+v, %v", h, err)
	}
}

func TestVSwitchesGiveVLANAndClusters(t *testing.T) {
	root := t.TempDir()
	write(t, VSwitchFile(root, "ingress"), "name: ingress\nvlan: 4000\nclusters:\n  a: {}\n  b: {}\n")
	got, err := OtherVSwitches(os.ReadFile, root, "")
	if err != nil || len(got) != 1 || got[0].Name != "ingress" || got[0].VLAN != 4000 || !got[0].Clusters["a"] || !got[0].Clusters["b"] {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestClustersAreSortedByFileName(t *testing.T) {
	root := t.TempDir()
	write(t, ClusterFile(root, "b"), "id: 1\n")
	write(t, ClusterFile(root, "a"), "id: 2\n")
	if got, err := Clusters(root); err != nil || !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("%v, %v", got, err)
	}
}

func TestHostsAreTheFileNames(t *testing.T) {
	root := t.TempDir()
	write(t, HostFile(root, "b"), "not: [a host file")
	write(t, HostFile(root, "a"), "name: other\n")
	write(t, filepath.Join(HostsDir(root), "notes.md"), "")
	if got, err := Hosts(root); err != nil || !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("%v, %v", got, err)
	}
}

func TestEntryFilesListsTheFilesNamedAfterTheirFolder(t *testing.T) {
	root := t.TempDir()
	write(t, EntryFile(root, "b"), "")
	write(t, EntryFile(root, "a"), "")
	write(t, filepath.Join(root, "kubernetes", "c", "other.autark8s.yaml"), "")
	write(t, filepath.Join(root, "kubernetes", "a", "extra.autark8s.yaml"), "")
	write(t, filepath.Join(root, "kubernetes", "d", "d.yaml"), "")
	got, err := EntryFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []Entry{{"a", "kubernetes/a/a.autark8s.yaml"}, {"b", "kubernetes/b/b.autark8s.yaml"}}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestNodesHaveTheirAddressRoleAndDisks(t *testing.T) {
	root := t.TempDir()
	write(t, ClusterFile(root, "a"), "name: a\n"+
		"id: 3\n"+
		"api_hostname: k8s.a.example.com\n"+
		"node_pools:\n"+
		"  workers:\n"+
		"    role: worker\n"+
		"    nodes:\n"+
		"      a-1: { host: h, storage_pool: vms, ip_last_octet: 21, data_disks: { z: {}, d: { storage_pool: data } } }\n"+
		"  control:\n"+
		"    role: controlplane\n"+
		"    nodes:\n"+
		"      b-2: { host: h, storage_pool: vms, ip_last_octet: 12 }\n"+
		"      b-1: { host: h, storage_pool: vms, ip_last_octet: 11 }\n")
	c, err := ReadCluster(root, "a")
	if err != nil {
		t.Fatal(err)
	}
	first, err := c.FirstControlPlane()
	if err != nil || first.Name != "b-1" || c.Address(first) != "10.32.3.11" || c.NodeCIDR() != "10.32.3.0/24" || c.APIHostname != "k8s.a.example.com" {
		t.Errorf("first control plane %+v of %+v, %v", first, c, err)
	}
	if len(c.Nodes) != 3 || c.Nodes[0].Name != "a-1" || !slices.Equal(c.Nodes[0].DataDisks, []DataDisk{{"d", "data"}, {"z", "vms"}}) {
		t.Errorf("nodes %+v", c.Nodes)
	}
}

func TestAddressBlocksAreInFileOrderAndFromOneVSwitch(t *testing.T) {
	root := t.TempDir()
	blocks := func() ([]AddressBlock, error) {
		switches, err := OtherVSwitches(os.ReadFile, root, "")
		if err != nil {
			t.Fatal(err)
		}
		return AddressBlocks(switches, "a")
	}
	if got, err := blocks(); err != nil || len(got) != 0 {
		t.Errorf("no vSwitch: %v, %v", got, err)
	}
	write(t, VSwitchFile(root, "one"), "name: one\nclusters:\n  a: { addresses: [{ ip: 198.51.100.4, prefix: 31 }, { ip: 198.51.100.2, prefix: 32 }] }\n")
	if got, err := blocks(); err != nil || !slices.Equal(got, []AddressBlock{{"198.51.100.4", 31}, {"198.51.100.2", 32}}) {
		t.Errorf("got %v, %v", got, err)
	}
	write(t, VSwitchFile(root, "two"), "name: two\nclusters:\n  a: {}\n")
	if _, err := blocks(); err == nil || !strings.Contains(err.Error(), "more than one vSwitch file: one, two") {
		t.Errorf("got %v", err)
	}
}

func TestProjectFoldersAreBuiltFromTheRootAndTakenApartAgain(t *testing.T) {
	if got := TofuDir("/p", "ci"); got != "/p/tofu/clusters/ci" {
		t.Errorf("TofuDir = %q", got)
	}
	if got := KubernetesDir("", "ci"); got != "kubernetes/ci" {
		t.Errorf("KubernetesDir without a root = %q", got)
	}
	if got := TalosDir("/p", "ci"); got != "/p/talos/ci" {
		t.Errorf("TalosDir = %q", got)
	}
	if got := HostsDir("/p"); got != "/p/topology/hosts" {
		t.Errorf("HostsDir = %q", got)
	}
	if c, ok := TofuCluster("tofu/clusters/ci"); !ok || c != "ci" {
		t.Errorf("TofuCluster = %q, %v", c, ok)
	}
	if c, ok := KubernetesCluster("kubernetes/ci"); !ok || c != "ci" {
		t.Errorf("KubernetesCluster = %q, %v", c, ok)
	}
	for _, rel := range []string{"tofu/clusters", "tofu/clusters/", "tofu/clusters/ci/sub", "tofu/dns", "kubernetes/ci", "x"} {
		if c, ok := TofuCluster(rel); ok {
			t.Errorf("TofuCluster(%q) = %q", rel, c)
		}
	}
}

func TestAProjectPathIsNotReadAsAPattern(t *testing.T) {
	parent := t.TempDir()
	root, sibling := filepath.Join(parent, "project[1]"), filepath.Join(parent, "project1")
	for _, dir := range []struct{ root, name string }{{root, "ours"}, {sibling, "theirs"}} {
		write(t, ClusterFile(dir.root, dir.name), "name: "+dir.name+"\n")
		write(t, EntryFile(dir.root, dir.name), "")
		write(t, VSwitchFile(dir.root, dir.name), "name: "+dir.name+"\n")
	}
	if clusters, err := Clusters(root); err != nil || !slices.Equal(clusters, []string{"ours"}) {
		t.Errorf("clusters %v, %v", clusters, err)
	}
	if entries, err := EntryFiles(root); err != nil || !slices.Equal(entries, []Entry{{Cluster: "ours", Path: "kubernetes/ours/ours.autark8s.yaml"}}) {
		t.Errorf("entry files %v, %v", entries, err)
	}
	if switches, err := OtherVSwitches(os.ReadFile, root, ""); err != nil || len(switches) != 1 || switches[0].Path != VSwitchFile(root, "ours") {
		t.Errorf("vSwitches %v, %v", switches, err)
	}
}
