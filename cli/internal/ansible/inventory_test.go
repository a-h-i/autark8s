// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ansible

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

const hostFields = "region: west\naddress: 192.0.2.1\nlibvirt_uri: qemu+ssh://root@192.0.2.1/system\nreserve_mib: 0\ncpus: {exclusive: [], shared: [0]}\nhardware: {memory_mib: 1}\n"

// hostAt is hostFields with an address of its own, by the last number.
func hostAt(last int) string {
	return strings.ReplaceAll(hostFields, "192.0.2.1", fmt.Sprintf("192.0.2.%d", last))
}

func TestInventoryOrderAndScalarTypes(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "autark8s.yaml"), "dns: {default: {cluster: {primary: 1.1.1.1, secondary: 1.0.0.1}}}\nadmins: {z: {ssh_key: ssh-ed25519 AAAAfirst}, b: {}, a: {ssh_key: ssh-ed25519 AAAAsecond}}\n", 0600)
	for last, host := range [][2]string{{"a-c", "0o17"}, {"ab", "0x10"}, {"a2", "1e3"}, {"a10", "'001'"}, {"yes", "'yes'"}} {
		name, id := host[0], host[1]
		write(t, filepath.Join(root, "topology/hosts", name+".yaml"), "name: "+name+"\nprovider_id: "+id+"\n"+hostAt(last+1), 0600)
	}
	raw, err := inventory(model.Open(root), []string{"ab"}, false)
	if err != nil {
		t.Fatal(err)
	}
	again, err := inventory(model.Open(root), []string{"yes"}, false)
	if err != nil || !bytes.Equal(raw, again) {
		t.Fatal("inventory changes with limit", err)
	}
	var group struct {
		Hosts struct {
			Hosts yaml.Node
			Vars  map[string]any
		}
	}
	if err := yaml.Unmarshal(raw, &group); err != nil {
		t.Fatal(err)
	}
	nodes := group.Hosts.Hosts.Content
	if len(nodes) != 10 {
		t.Fatal(len(nodes))
	}
	for i, want := range []string{"a-c", "a10", "a2", "ab", "yes"} {
		if nodes[i*2].Value != want {
			t.Errorf("position %d: %s", i, nodes[i*2].Value)
		}
		var h map[string]any
		if err := nodes[i*2+1].Decode(&h); err != nil {
			t.Fatal(err)
		}
		if h["provider_id"] != []any{15, "001", 1000, 16, "yes"}[i] {
			t.Errorf("provider %s: %#v", want, h["provider_id"])
		}
		if h["alloy_ingest_url"] != "" {
			t.Errorf("%s sends to %#v in a project without an ingest", want, h["alloy_ingest_url"])
		}
	}
	vars := group.Hosts.Vars
	if !reflect.DeepEqual(vars["admin_ssh_keys"], []any{"ssh-ed25519 AAAAfirst z", "ssh-ed25519 AAAAsecond a"}) {
		t.Error("wrong keys")
	}
}

func TestInventoryIsUnsafeAsAWhole(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "autark8s.yaml"), "admins: {ada: {ssh_key: ssh-ed25519 AAAA}}\ndns: {infra: {zone: example.org}, default: {host: {primary: 192.0.2.8, secondary: 192.0.2.9}}}\n", 0600)
	storage := "storage: {system: {on: nvme-1, boot_gib: 1, root_gib: 20, encrypted: false, fs: xfs}, volume_groups: {vms: {on: nvme-1, encrypted: true}}}\n"
	hardware := "hardware: {memory_mib: 1, uplink: {mac: '02:00:00:00:00:01'}, drives: [{id: nvme-1, model: m, type: nvme, capacity_gib: 20}]}"
	for i, name := range []string{"a", "b"} {
		host := "name: " + name + "\nprovider_id: server\n" + strings.Replace(hostAt(i+1), "hardware: {memory_mib: 1}", hardware, 1) + storage
		write(t, filepath.Join(root, "topology/hosts", name+".yaml"), host, 0600)
	}
	node := "vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: images, system_disk_gib: 10"
	cluster := "name: blue\nid: 7\nrequirements: {data: internal}\ntalos_version: v1.10.0\nkubernetes_version: v1.33.0\nextensions: []\napi_hostname: api.example.org\nhosts: [a, b]\nnode_pools:\n"
	cluster += "  cp: {role: controlplane, nodes: {one: {host: a, ip_last_octet: 10, " + node + "}, two: {host: b, ip_last_octet: 11, " + node + "}}}\n"
	write(t, filepath.Join(root, "topology/clusters/blue.yaml"), cluster, 0600)
	write(t, filepath.Join(root, "topology/vswitches/v.yaml"), "name: v\nvlan: 4000\nclusters:\n  blue: {addresses: []}\n", 0600)
	raw, err := inventory(model.Open(root), []string{"a"}, false)
	if err != nil {
		t.Fatal(err)
	}
	var document yaml.Node
	if err := yaml.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	if root := document.Content[0]; root.Tag != "!unsafe" {
		t.Errorf("root tag %s: Ansible would template the inventory's strings", root.Tag)
	}
	var walk func(n *yaml.Node)
	walk = func(n *yaml.Node) {
		for _, child := range n.Content {
			if child.Tag == "!unsafe" && child.Kind == yaml.ScalarNode {
				t.Errorf("%q is tagged, so Ansible would read it as an unquoted value", child.Value)
			}
			walk(child)
		}
	}
	walk(document.Content[0])
}

func TestAFaultInAnAdminsKeyIsRefusedWithoutTheKey(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "topology/hosts/a.yaml"), "name: a\n"+hostFields, 0600)
	for _, key := range []string{"''", "' '", "[]", "[private-marker]", "{private-marker: x}", "17"} {
		write(t, filepath.Join(root, "autark8s.yaml"), "admins: {ada: {ssh_key: ssh-ed25519 AAAA}, grace: {ssh_key: "+key+"}}\n", 0600)
		raw, err := inventory(model.Open(root), []string{"a"}, false)
		if err == nil || !strings.Contains(err.Error(), "/admins/grace/ssh_key") || strings.Contains(err.Error(), "private-marker") || raw != nil {
			t.Errorf("ssh_key %s: got %v", key, err)
		}
	}
	write(t, filepath.Join(root, "autark8s.yaml"), "admins: {\"grace\\nand more\": {ssh_key: []}}\n", 0600)
	if _, err := inventory(model.Open(root), []string{"a"}, false); err == nil || !strings.Contains(err.Error(), "/admins") || strings.Contains(err.Error(), "and more") {
		t.Errorf("an admin's name of two lines: got %v", err)
	}
}

func TestInventoryRereadsAndRefusesIncompleteInputs(t *testing.T) {
	root := t.TempDir()
	settings := filepath.Join(root, "autark8s.yaml")
	host := filepath.Join(root, "topology/hosts/a.yaml")
	write(t, settings, "dns: {infra: {zone: example.org}}\nobservability: {ingest: {cluster: observability}}", 0600)
	write(t, host, "name: a\n"+hostFields, 0600)
	check := func(want string) {
		t.Helper()
		raw, err := inventory(model.Open(root), []string{"a"}, false)
		if err == nil || !strings.Contains(err.Error(), want) || len(raw) != 0 {
			t.Errorf("expected %q, got %v", want, err)
		}
	}
	raw, err := inventory(model.Open(root), []string{"a"}, false)
	if err != nil || !bytes.Contains(raw, []byte("https://observability.example.org")) {
		t.Fatal(err)
	}
	write(t, settings, "dns: {default: {host: {primary: 192.0.2.1}}}", 0600)
	check("secondary")
	write(t, settings, "observability: {ingest: {}}", 0600)
	check("observability.ingest")
	write(t, settings, "admins: {}\ndns: private-marker\n", 0600)
	raw, err = inventory(model.Open(root), []string{"a"}, false)
	if err == nil || !strings.Contains(err.Error(), "autark8s.yaml") || strings.Contains(err.Error(), "private-marker") || len(raw) != 0 {
		t.Errorf("got %v", err)
	}
	write(t, settings, "", 0600)
	for _, id := range []string{".inf", ".nan", "1.5"} {
		write(t, host, "name: a\n"+hostFields+"provider_id: "+id+"\n", 0600)
		check("provider_id")
	}
	write(t, host, "name: a\n"+hostFields+"---\nname: b\n", 0600)
	check("document")
	if err := os.Remove(host); err != nil {
		t.Fatal(err)
	}
	check("a.yaml")
}

func TestClusterMembershipAndDuplicateNodes(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "autark8s.yaml"), "", 0600)
	for i, name := range []string{"a", "ab", "a-c"} {
		write(t, filepath.Join(root, "topology/hosts", name+".yaml"), "name: "+name+"\n"+strings.Replace(hostAt(i+1), "memory_mib: 1", "memory_mib: 1, uplink: {mac: '02:00:00:00:00:01'}", 1), 0600)
	}
	cluster := "name: blue\nid: 7\nrequirements: {data: internal}\ntalos_version: v1.10.0\nkubernetes_version: v1.33.0\nextensions: []\napi_hostname: api.example.org\nhosts: [ab, a-c]\nnode_pools:\n"
	node := "vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: images, system_disk_gib: 10"
	cluster += "  first: {role: controlplane, nodes: {n: {host: ab, ip_last_octet: 10, " + node + "}}}\n"
	cluster += "  second: {role: worker, nodes: {n: {host: a-c, ip_last_octet: 11, " + node + "}}}\n"
	file := filepath.Join(root, "topology/clusters/blue.yaml")
	write(t, file, cluster, 0600)
	if _, err := inventory(model.Open(root), []string{"a"}, false); err == nil || !strings.Contains(err.Error(), "blue") || !strings.Contains(err.Error(), "duplicate node n") {
		t.Fatal(err)
	}
	write(t, file, strings.Replace(cluster, "n: {host: a-c", "m: {host: a-c", 1), 0600)
	raw, err := inventory(model.Open(root), []string{"a"}, false)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Hosts struct {
			Hosts map[string]struct {
				Clusters []struct{ Controlplanes, API_Peers []any }
			}
		}
	}
	if err := yaml.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	members := result.Hosts.Hosts
	if len(members["a"].Clusters) != 0 || len(members["a-c"].Clusters) != 1 || len(members["ab"].Clusters) != 1 {
		t.Fatal("wrong cluster membership")
	}
	worker := members["a-c"].Clusters[0]
	if !reflect.DeepEqual(worker.Controlplanes, []any{}) || !reflect.DeepEqual(worker.API_Peers, []any{}) {
		t.Fatal("worker has control planes or peers")
	}
	for _, sw := range []string{"one", "two"} {
		write(t, filepath.Join(root, "topology/vswitches", sw+".yaml"), "name: "+sw+"\nvlan: 4000\nclusters: {blue: {addresses: []}}\n", 0600)
	}
	if _, err := inventory(model.Open(root), []string{"a"}, false); err == nil || !strings.Contains(err.Error(), "more than one vSwitch") {
		t.Fatal(err)
	}
}

func TestInventoryGivesEachHostTheIDsOfItsDrives(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "autark8s.yaml"), "", 0600)
	const drives = "hardware: {memory_mib: 1, drives: [{id: nvme-2, model: m, type: nvme, capacity_gib: 20}, {id: ata-1, model: n, type: hdd, capacity_gib: 30}]}"
	write(t, filepath.Join(root, "topology/hosts/a.yaml"), "name: a\n"+strings.Replace(hostFields, "hardware: {memory_mib: 1}", drives, 1), 0600)
	write(t, filepath.Join(root, "topology/hosts/b.yaml"), "name: b\n"+hostAt(2), 0600)
	raw, err := inventory(model.Open(root), []string{"a"}, false)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Hosts struct {
			Hosts map[string]struct {
				Drives []string `yaml:"hardware_drives"`
			}
		}
	}
	if err := yaml.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]string{"a": {"nvme-2", "ata-1"}, "b": {}} {
		if got := result.Hosts.Hosts[name].Drives; !reflect.DeepEqual(got, want) {
			t.Errorf("%s has the drives %#v, want %#v", name, got, want)
		}
	}
}

func TestAVSwitchWithoutAVLANStopsTheInventoryOfTheClusterOnIt(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "autark8s.yaml"), "", 0600)
	write(t, filepath.Join(root, "topology/hosts/a.yaml"), "name: a\n"+strings.Replace(hostFields, "memory_mib: 1", "memory_mib: 1, uplink: {mac: '02:00:00:00:00:01'}", 1), 0600)
	write(t, filepath.Join(root, "topology/clusters/blue.yaml"), "name: blue\nid: 7\nrequirements: {data: internal}\ntalos_version: v1.10.0\nkubernetes_version: v1.33.0\nextensions: []\napi_hostname: api.example.org\nhosts: [a]\nnode_pools:\n"+
		"  cp: {role: controlplane, nodes: {n: {host: a, ip_last_octet: 10, vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: images, system_disk_gib: 10}}}\n", 0600)
	write(t, filepath.Join(root, "topology/vswitches/sw.yaml"), "name: sw\nclusters: {blue: {addresses: []}}\n", 0600)
	raw, err := inventory(model.Open(root), []string{"a"}, false)
	if want := "topology/clusters/blue.yaml: vswitches/sw.yaml has no vlan"; err == nil || err.Error() != want || raw != nil {
		t.Errorf("got %v, want %s", err, want)
	}
}

func TestAPIPeersInHostNameByteOrder(t *testing.T) {
	hosts := object{}
	for name, address := range map[string]string{"ab": "192.0.2.1", "a-c": "192.0.2.2", "z": "192.0.2.3"} {
		hosts[name] = object{"ansible_host": address, "uplink_mac": "02:00:00:00:00:01", "clusters": []any{}}
	}
	cluster := topology.Cluster{Name: "blue", ID: 7, Hosts: []string{"ab", "a-c", "z"}, Nodes: []topology.Node{
		{Name: "cp1", Host: "ab", ControlPlane: true, IPLastOctet: 10},
		{Name: "cp2", Host: "a-c", ControlPlane: true, IPLastOctet: 11},
		{Name: "cp3", Host: "z", ControlPlane: true, IPLastOctet: 12},
	}}
	if err := addCluster(hosts, cluster, nil); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]string{
		"ab":  {"a-c", "z"},
		"a-c": {"ab", "z"},
		"z":   {"a-c", "ab"},
	} {
		entry := hosts[name].(object)["clusters"].([]any)[0].(object)
		var got []string
		for _, peer := range entry["api_peers"].([]any) {
			got = append(got, peer.(object)["name"].(string))
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s peers = %v, want %v", name, got, want)
		}
	}
}

func TestInventoryRefusesATopologyFolderItCannotList(t *testing.T) {
	for name, spoil := range map[string]func(dir string) error{
		"a file in its place":        func(dir string) error { return os.WriteFile(dir, nil, 0o600) },
		"a folder named like a file": func(dir string) error { return os.MkdirAll(filepath.Join(dir, "zzz.yaml"), 0o700) },
		"a pipe": func(dir string) error {
			return errors.Join(os.Mkdir(dir, 0o700), syscall.Mkfifo(filepath.Join(dir, "zzz.yaml"), 0o600))
		},
		"a link to nothing": func(dir string) error {
			return errors.Join(os.Mkdir(dir, 0o700), os.Symlink("gone", filepath.Join(dir, "zzz.yaml")))
		},
	} {
		for _, kind := range []string{"clusters", "vswitches", "hosts"} {
			root := t.TempDir()
			write(t, filepath.Join(root, "autark8s.yaml"), "admins: {}\n", 0600)
			dir := filepath.Join(root, "topology", kind)
			if kind != "hosts" {
				write(t, filepath.Join(root, "topology/hosts/a.yaml"), "name: a\n"+hostFields, 0600)
			} else if err := os.Mkdir(filepath.Join(root, "topology"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := spoil(dir); err != nil {
				t.Fatal(err)
			}
			if raw, err := inventory(model.Open(root), []string{"a"}, false); err == nil || raw != nil || !strings.Contains(err.Error(), "topology/"+kind) {
				t.Errorf("%s, %s: got %v", kind, name, err)
			}
		}
	}
}
