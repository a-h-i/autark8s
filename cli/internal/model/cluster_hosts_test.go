// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const nodeSizes = "vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: vms, system_disk_gib: 10"

// spreadProject is a project whose cluster ci has VMs on a and b, in a file changed by the pairs of old and new text.
func spreadProject(t *testing.T, oldnew ...string) string {
	t.Helper()
	text := strings.Split(cluster("ci"), "hosts:")[0] + "hosts: [a, b]\n# Where the VMs are.\nnode_pools:\n" +
		"  control: {role: controlplane, nodes: {cp-1: {ip_last_octet: 10, " + nodeSizes + ", host: a}, cp-2: {ip_last_octet: 11, " + nodeSizes + ", host: b}}}\n" +
		"  spare: {role: worker, nodes: {spare-1: {ip_last_octet: 12, " + nodeSizes + ", host: a}}}\n"
	for i := 0; i < len(oldnew); i += 2 {
		if !strings.Contains(text, oldnew[i]) {
			t.Fatalf("the cluster file does not hold %q", oldnew[i])
		}
		text = strings.Replace(text, oldnew[i], oldnew[i+1], 1)
	}
	root := t.TempDir()
	writeFile(t, root, ciFile, text)
	return root
}

// hostsOf is the hosts the cluster's file lists, and the host of each VM by its pool.
func hostsOf(t *testing.T, root string) (hosts any, vms map[string]map[string]any) {
	t.Helper()
	data := fileData(t, root, ciFile)
	vms = map[string]map[string]any{}
	pools, _ := data["node_pools"].(map[string]any)
	for pool, content := range pools {
		vms[pool] = map[string]any{}
		for name, node := range content.(map[string]any)["nodes"].(map[string]any) {
			vms[pool][name] = node.(map[string]any)["host"]
		}
	}
	return data["hosts"], vms
}

func TestRemovingAHostMovesOrDropsItsVMsAndLeavesTheOthers(t *testing.T) {
	for name, c := range map[string]struct {
		moves map[string]string
		hosts []any
		vms   map[string]map[string]any
	}{
		"every VM dropped, and with it the pool that is left empty": {nil, []any{"b"}, map[string]map[string]any{"control": {"cp-2": "b"}}},
		"a move to a host that joins the cluster": {map[string]string{"cp-1": "c"}, []any{"b", "c"},
			map[string]map[string]any{"control": {"cp-1": "c", "cp-2": "b"}}},
		"a move to a host the cluster has": {map[string]string{"spare-1": "b"}, []any{"b"},
			map[string]map[string]any{"control": {"cp-2": "b"}, "spare": {"spare-1": "b"}}},
	} {
		t.Run(name, func(t *testing.T) {
			root := spreadProject(t)
			c1 := openCluster(t, root)
			if err := c1.RemoveHost("a", c.moves); err != nil {
				t.Fatal(err)
			}
			saved, err := c1.Save()
			if err != nil || len(saved.Changed) != 1 {
				t.Fatalf("saved %v, %v", saved, err)
			}
			hosts, vms := hostsOf(t, root)
			if !reflect.DeepEqual(hosts, any(c.hosts)) || !reflect.DeepEqual(vms, c.vms) {
				t.Errorf("hosts %v, VMs %v\nwant %v, %v", hosts, vms, c.hosts, c.vms)
			}
			if text := textOf(t, root, ciFile); !strings.Contains(text, "# Where the VMs are.") {
				t.Errorf("the comment is gone:\n%s", text)
			}
		})
	}
}

func TestRemovingAHostGoesPastAFaultInAnotherField(t *testing.T) {
	for name, change := range map[string][]string{
		"an unknown field": {"id: 7", "idd: 7"},
		"a faulty signal":  {"id: 7", "id: 7\ntelemetry: {signals: [nothing]}"},
	} {
		root := spreadProject(t, change...)
		p := Open(root)
		c, err := p.Cluster("ci")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := c.RemoveHost("a", nil); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := c.Save(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if hosts, _ := hostsOf(t, root); !reflect.DeepEqual(hosts, any([]any{"b"})) {
			t.Errorf("%s: hosts %v", name, hosts)
		}
		if !strings.Contains(p.Elsewhere(), ciFile) {
			t.Errorf("%s: warning %q", name, p.Elsewhere())
		}
	}
}

func TestAnotherChangeBesideARemovedHostIsRefusedForAnUnknownField(t *testing.T) {
	root := spreadProject(t, "id: 7", "id: 7\nidd: 8")
	before := textOf(t, root, ciFile)
	c := openCluster(t, root)
	if err := c.RemoveHost("a", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AddSignals("metrics"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Save(); err == nil || !strings.Contains(err.Error(), "idd") {
		t.Errorf("got %v", err)
	}
	if textOf(t, root, ciFile) != before {
		t.Error("the file changed")
	}
}

func TestRemovingAHostRefusesAFaultInThePlacesOfTheVMs(t *testing.T) {
	for name, c := range map[string]struct{ old, new, says string }{
		"a misspelt field of a VM on another host": {"ip_last_octet: 11, vcpu", "ip_last_octet: 11, vpcu", "vpcu"},
		"a VM on two hosts":                        {"host: b}", "host: [a, b]}", "/node_pools/control/nodes/cp-2/host"},
		"a host that is no name":                   {"hosts: [a, b]", "hosts: [a, 7]", "/hosts/1"},
	} {
		c1 := openCluster(t, spreadProject(t, c.old, c.new))
		if err := c1.RemoveHost("a", nil); err == nil || !strings.Contains(err.Error(), c.says) || !strings.HasPrefix(err.Error(), ciFile) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestRemovingAHostRefusesToLeaveNoVM(t *testing.T) {
	root := spreadProject(t, "hosts: [a, b]", "hosts: [a]", "host: b}", "host: a}")
	before := textOf(t, root, ciFile)
	c := openCluster(t, root)
	if err := c.RemoveHost("a", nil); err == nil || !strings.HasPrefix(err.Error(), ciFile) || !strings.Contains(err.Error(), "/node_pools") {
		t.Errorf("got %v", err)
	}
	if textOf(t, root, ciFile) != before {
		t.Error("the file changed")
	}
}

// The provider's ID of a vSwitch that was just made is saved whatever happened to these files; the next step is refused.
func TestAChangedClusterOrHostFileRefusesTheCheckAndNotTheSave(t *testing.T) {
	for _, rel := range []string{"topology/clusters/ci.yaml", "topology/hosts/a.yaml"} {
		root := switchProject(t, map[string]string{"new": "name: new\nvlan: 4001\nsubnets: []\nclusters: {ci: {addresses: []}}\n"})
		writeFile(t, root, "topology/hosts/a.yaml", "name: a\naddress: 192.0.2.1\n")
		v, err := Open(root).VSwitch("new")
		if err != nil {
			t.Fatal(err)
		}
		defer v.Close()
		hosts, err := v.Hosts("address")
		if err != nil || len(hosts) != 1 || hosts[0].Name != "a" || hosts[0].Address != "192.0.2.1" {
			t.Fatalf("hosts %v, %v", hosts, err)
		}
		if err := v.Check(); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, rel)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, root, rel, string(raw)+"# edited\n")
		if err := v.Check(); err == nil || err.Error() != path+" changed during operation" {
			t.Errorf("check after an edit of %s: %v", rel, err)
		}
		if err := v.SetID(77); err != nil {
			t.Fatal(err)
		}
		if err := v.Save(); err != nil {
			t.Errorf("save after an edit of %s: %v", rel, err)
		}
		if got := data(t, root, "new")["provider_id"]; got != 77 {
			t.Errorf("provider_id is %v", got)
		}
	}
}
