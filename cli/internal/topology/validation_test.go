// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/topology/topologytest"
)

func TestInvalidProjectValuesArePrivate(t *testing.T) {
	for _, raw := range []string{"trust: {roots: [private-marker/../x]}", "dns: {default: {host: {primary: private-marker, secondary: ::1}}}", "1: private-marker", "trust: {roots: [private-marker", "dns: {infra: {zone: private-marker!}}"} {
		_, err := Validate("autark8s.yaml", []byte(raw))
		if err == nil || !strings.Contains(err.Error(), "autark8s.yaml") || strings.Contains(err.Error(), "private-marker") {
			t.Errorf("unsafe failure: %v", err)
		}
	}
}

func TestInvalidYAMLNamesTheParsersLineAndNoValue(t *testing.T) {
	for raw, want := range map[string]string{
		"name: a\nprivate-marker: x: y\n":               "invalid YAML near line 2",
		"name: a\nprivate-marker: 1\nprivate-marker: 2": "invalid YAML near line 3",
		"name: a\nb: *private-marker\n":                 "invalid YAML near line 2",
		"name: a\n'line 7: private-marker': *line\n":    "invalid YAML near line 2",
	} {
		_, err := Validate("topology/hosts/a.yaml", []byte(raw))
		if want = "topology/hosts/a.yaml: " + want; err == nil || err.Error() != want {
			t.Errorf("%q: got %v, want %q", raw, err, want)
		}
	}
}

func TestNodeNamesAreUniqueWithinOneCluster(t *testing.T) {
	node := "vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: vms, system_disk_gib: 10, host: a"
	cluster := "name: blue\nid: 7\nrequirements: {data: internal}\ntalos_version: v1.10.0\nkubernetes_version: v1.33.0\nextensions: []\napi_hostname: api.example.org\nhosts: [a]\nnode_pools:\n"
	cluster += "  first: {role: controlplane, nodes: {primary: {ip_last_octet: 10, " + node + "}}}\n"
	cluster += "  second: {role: worker, nodes: {primary: {ip_last_octet: 11, " + node + "}}}\n"
	if _, err := Validate("topology/clusters/blue.yaml", []byte(cluster)); err == nil || !strings.Contains(err.Error(), "blue") || !strings.Contains(err.Error(), "duplicate node primary") {
		t.Fatal(err)
	}
	valid := strings.Replace(cluster, "primary:", "other:", 1)
	for _, name := range []string{"blue", "green"} {
		if _, err := Validate("topology/clusters/"+name+".yaml", []byte(strings.Replace(valid, "name: blue", "name: "+name, 1))); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOnlyAWorkerPoolRunsPodsInUserNamespaces(t *testing.T) {
	cluster := func(controlplane, worker string) []byte {
		node := "vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: vms, system_disk_gib: 10, host: a"
		return []byte("name: ci\nid: 7\nrequirements: {data: internal}\ntalos_version: v1.15.0\nkubernetes_version: v1.37.4\nextensions: []\napi_hostname: api.example.org\nhosts: [a]\nnode_pools:\n" +
			"  cp: {role: controlplane, " + controlplane + "nodes: {cp-1: {ip_last_octet: 10, " + node + "}}}\n" +
			"  jobs: {role: worker, " + worker + "nodes: {jobs-1: {ip_last_octet: 11, " + node + "}}}\n")
	}
	for _, worker := range []string{"", "user_namespaces: true, ", "user_namespaces: false, "} {
		if _, err := Validate("topology/clusters/ci.yaml", cluster("", worker)); err != nil {
			t.Errorf("a worker pool with %q: %v", worker, err)
		}
	}
	for want, raw := range map[string][]byte{
		"/node_pools/cp/user_namespaces":   cluster("user_namespaces: true, ", ""),
		"/node_pools/jobs/user_namespaces": cluster("", "user_namespaces: runners, "),
	} {
		if _, err := Validate("topology/clusters/ci.yaml", raw); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want a refusal of %s", err, want)
		}
	}
}

func TestAFileHoldsOneYAMLDocument(t *testing.T) {
	for path, doc := range map[string]string{
		"topology/vswitches/sw.yaml": "name: sw\nvlan: 4000\nclusters: {}\n",
		"autark8s.yaml":              "admins: {}\n",
	} {
		if _, err := Validate(path, []byte("---\n"+doc)); err != nil {
			t.Errorf("one document after a ---: %v", err)
		}
		broken := map[string]string{"topology/vswitches/sw.yaml": "6", "autark8s.yaml": "4"}[path]
		for second, said := range map[string]string{doc: "expected one YAML document", "": "expected one YAML document", "private-marker: [": "invalid YAML near line " + broken} {
			_, err := Validate(path, []byte(doc+"---\n"+second))
			if want := path + ": " + said; err == nil || err.Error() != want {
				t.Errorf("second document %q: got %v, want %q", second, err, want)
			}
		}
	}
}

func TestAReferenceToAReservedNameIsRefusedAsReserved(t *testing.T) {
	cluster := topologytest.Cluster(t, "name: ci\nnode_pools: { cp: { role: controlplane, nodes: { cp-1: { host: all } } } }\n")
	const want = "topology/clusters/ci.yaml:\n" +
		"  - at '/hosts/0': is a reserved name, which no host can have\n" +
		"  - at '/node_pools/cp/nodes/cp-1/host': is a reserved name, which no host can have"
	if _, err := Validate("topology/clusters/ci.yaml", []byte(cluster)); err == nil || err.Error() != want {
		t.Errorf("a cluster's hosts: got %v, want %s", err, want)
	}
	_, err := Validate("topology/vswitches/blue.yaml", []byte("name: blue\nvlan: 4000\nclusters: { hosts: { addresses: [] } }\n"))
	const reserved = "topology/vswitches/blue.yaml:\n  - 'hosts' is a reserved name, which no cluster can have, in clusters"
	if err == nil || err.Error() != reserved {
		t.Errorf("a vSwitch's cluster: got %v, want %s", err, reserved)
	}
}

func TestABadPropertyNameSaysItsSectionWithoutAnUnreliablePlace(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"system", "topology/hosts/a.yaml:\n  - invalid propertyName 'system' in volume_groups"},
		{"'my group'", "topology/hosts/a.yaml:\n  - invalid propertyName '<key>' in volume_groups"},
	} {
		host := topologytest.Host(t, "name: a\nstorage: { volume_groups: { "+tc.name+": { on: nvme-a } } }\n")
		for range 12 {
			_, err := Validate("topology/hosts/a.yaml", []byte(host))
			if err == nil || err.Error() != tc.want {
				t.Fatalf("%s: got %v, want %s", tc.name, err, tc.want)
			}
		}
	}
}

func TestAVMAndItsPoolMayHaveAReservedName(t *testing.T) {
	cluster := topologytest.Cluster(t, "name: ci\nnode_pools: { all: { role: controlplane, nodes: { localhost: { host: host-1 } } } }\n")
	if _, err := Validate("topology/clusters/ci.yaml", []byte(cluster)); err != nil {
		t.Error(err)
	}
}
