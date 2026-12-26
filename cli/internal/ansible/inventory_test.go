// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ansible

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const hostFields = "region: west\naddress: 192.0.2.1\nlibvirt_uri: qemu:///system\nreserve_mib: 0\ncpus: {exclusive: [], shared: [0]}\nhardware: {memory_mib: 1}\n"

func TestInventoryOrderAndScalarTypes(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "autark8s.yaml"), "repo: {known_hosts: x}\ndns: {acme_email: nope, default: {cluster: {primary: 1.1.1.1}}}\nadmins: {z: {ssh_key: first}, b: {}, a: {ssh_key: second}, c: {ssh_key: null}}\n", 0600)
	for name, id := range map[string]string{"a-c": "0o17", "ab": "0x10", "a2": "1e3", "a10": "'001'", "yes": "'yes'"} {
		write(t, filepath.Join(root, "topology/hosts", name+".yaml"), "name: "+name+"\nprovider_id: "+id+"\n"+hostFields, 0600)
	}
	raw, err := inventory(root, []string{"ab"})
	if err != nil {
		t.Fatal(err)
	}
	again, err := inventory(root, []string{"yes"})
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
	}
	vars := group.Hosts.Vars
	if _, ok := vars["alloy_ingest_url_unencrypted"]; ok {
		t.Error("unexpected URL")
	}
	if !reflect.DeepEqual(vars["admin_ssh_keys"], []any{"first z", "second a"}) {
		t.Error("wrong keys")
	}
}

func TestInventoryTagsEveryStringValueUnsafe(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "autark8s.yaml"), "admins: {ada: {ssh_key: key}}\ndns: {infra: {zone: example.org}, default: {host: {primary: 192.0.2.8, secondary: 192.0.2.9}}}\n", 0600)
	storage := "storage: {system: {on: nvme-1, boot_gib: 1, root_gib: 20, encrypted: false, fs: xfs}, volume_groups: {vms: {on: nvme-1, encrypted: true}}}\n"
	hardware := "hardware: {memory_mib: 1, uplink: {mac: '02:00:00:00:00:01'}, drives: [{id: nvme-1, model: m, type: nvme, capacity_gib: 20}]}"
	for _, name := range []string{"a", "b"} {
		host := "name: " + name + "\nprovider_id: server\n" + strings.Replace(hostFields, "hardware: {memory_mib: 1}", hardware, 1) + storage
		write(t, filepath.Join(root, "topology/hosts", name+".yaml"), host, 0600)
	}
	node := "vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: vms, system_disk_gib: 10"
	cluster := "name: blue\nid: 7\nrequirements: {data: internal}\ntalos_version: v1.10.0\nkubernetes_version: v1.33.0\nextensions: []\napi_hostname: api.example.org\nhosts: [a, b]\nnode_pools:\n"
	cluster += "  cp: {role: controlplane, nodes: {one: {host: a, ip_last_octet: 10, " + node + "}, two: {host: b, ip_last_octet: 11, " + node + "}}}\n"
	write(t, filepath.Join(root, "topology/clusters/blue.yaml"), cluster, 0600)
	raw, err := inventory(root, []string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	var document yaml.Node
	if err := yaml.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	unsafe := map[string]bool{}
	var walk func(path string, n *yaml.Node)
	walk = func(path string, n *yaml.Node) {
		switch n.Kind {
		case yaml.MappingNode:
			for i := 0; i < len(n.Content); i += 2 {
				walk(path+"."+n.Content[i].Value, n.Content[i+1])
			}
		case yaml.DocumentNode, yaml.SequenceNode:
			for _, item := range n.Content {
				walk(path, item)
			}
		case yaml.ScalarNode:
			switch n.Tag {
			case "!unsafe":
				unsafe[path] = true
			case "!!str":
				t.Errorf("%s: %q is a string Ansible would template", path, n.Value)
			}
		}
	}
	walk("", &document)
	for _, path := range []string{
		".hosts.vars.admin_ssh_keys", ".hosts.vars.trust_roots_pem", ".hosts.vars.alloy_ingest_url_unencrypted",
		".hosts.hosts.a.ansible_host", ".hosts.hosts.a.provider_id", ".hosts.hosts.a.storage.system.on",
		".hosts.hosts.a.hardware_drives", ".hosts.hosts.a.resolvers_servers", ".hosts.hosts.a.clusters.api_peers.address",
	} {
		if !unsafe[path] {
			t.Errorf("%s: not tagged !unsafe", path)
		}
	}
}

func TestAnAdminsSSHKeyIsOneNonEmptyString(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "topology/hosts/a.yaml"), "name: a\n"+hostFields, 0600)
	for _, key := range []string{"''", "' '", "[private-marker]", "[]", "{private-marker: x}", "17"} {
		write(t, filepath.Join(root, "autark8s.yaml"), "admins: {ada: {ssh_key: first}, grace: {ssh_key: "+key+"}}\n", 0600)
		raw, err := inventory(root, []string{"a"})
		if want := `autark8s.yaml: the ssh_key of admin "grace" must be one SSH public key`; err == nil || err.Error() != want || raw != nil {
			t.Errorf("ssh_key %s: got %v, want %q", key, err, want)
		}
	}
	write(t, filepath.Join(root, "autark8s.yaml"), "admins: {\"grace\\nand more\": {ssh_key: []}}\n", 0600)
	want := `autark8s.yaml: the ssh_key of admin "grace\nand more" must be one SSH public key`
	if _, err := inventory(root, []string{"a"}); err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

func TestInventoryRereadsAndRefusesIncompleteInputs(t *testing.T) {
	root := t.TempDir()
	settings := filepath.Join(root, "autark8s.yaml")
	host := filepath.Join(root, "topology/hosts/a.yaml")
	write(t, settings, "dns: {infra: {zone: example.org}}", 0600)
	write(t, host, "name: a\n"+hostFields, 0600)
	check := func(want string) {
		t.Helper()
		raw, err := inventory(root, []string{"a"})
		if err == nil || !strings.Contains(err.Error(), want) || len(raw) != 0 {
			t.Errorf("expected %q, got %v", want, err)
		}
	}
	raw, err := inventory(root, []string{"a"})
	if err != nil || !bytes.Contains(raw, []byte("https://observability.example.org")) {
		t.Fatal(err)
	}
	write(t, settings, "dns: {default: {host: {primary: 192.0.2.1}}}", 0600)
	check("secondary")
	write(t, settings, "observability: {base_remote_url: http://example.org}", 0600)
	check("base_remote_url")
	write(t, settings, "admins: {}\ndns: private-marker\n", 0600)
	raw, err = inventory(root, []string{"a"})
	if want := "autark8s.yaml: invalid inventory settings near line 2"; err == nil || err.Error() != want || len(raw) != 0 {
		t.Errorf("got %v, want %q", err, want)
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
	for _, name := range []string{"a", "ab", "a-c"} {
		write(t, filepath.Join(root, "topology/hosts", name+".yaml"), "name: "+name+"\n"+strings.Replace(hostFields, "memory_mib: 1", "memory_mib: 1, uplink: {mac: '02:00:00:00:00:01'}", 1), 0600)
	}
	cluster := "name: blue\nid: 7\nrequirements: {data: internal}\ntalos_version: v1.10.0\nkubernetes_version: v1.33.0\nextensions: []\napi_hostname: api.example.org\nhosts: [ab, a-c]\nnode_pools:\n"
	node := "vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: vms, system_disk_gib: 10"
	cluster += "  first: {role: controlplane, nodes: {n: {host: ab, ip_last_octet: 10, " + node + "}}}\n"
	cluster += "  second: {role: worker, nodes: {n: {host: a-c, ip_last_octet: 11, " + node + "}}}\n"
	file := filepath.Join(root, "topology/clusters/blue.yaml")
	write(t, file, cluster, 0600)
	if _, err := inventory(root, []string{"a"}); err == nil || !strings.Contains(err.Error(), "blue") || !strings.Contains(err.Error(), "duplicate node n") {
		t.Fatal(err)
	}
	write(t, file, strings.Replace(cluster, "n: {host: a-c", "m: {host: a-c", 1), 0600)
	raw, err := inventory(root, []string{"a"})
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
	if _, err := inventory(root, []string{"a"}); err == nil || !strings.Contains(err.Error(), "more than one vSwitch") {
		t.Fatal(err)
	}
}

func TestAPIPeersInHostNameByteOrder(t *testing.T) {
	hosts := object{}
	for name, address := range map[string]string{"ab": "192.0.2.1", "a-c": "192.0.2.2", "z": "192.0.2.3"} {
		hosts[name] = object{"ansible_host": address, "uplink_mac": "02:00:00:00:00:01", "clusters": []any{}}
	}
	nodes := object{
		"cp1": object{"host": "ab", "ip_last_octet": 10},
		"cp2": object{"host": "a-c", "ip_last_octet": 11},
		"cp3": object{"host": "z", "ip_last_octet": 12},
	}
	cluster := object{
		"name": "blue", "id": 7, "hosts": []any{"ab", "a-c", "z"},
		"node_pools": object{"cp": object{"role": "controlplane", "nodes": nodes}},
	}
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
