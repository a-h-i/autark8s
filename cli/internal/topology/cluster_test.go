// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"reflect"
	"testing"
)

func TestClusterPartsJudgesAndGivesOnlyTheNamedFields(t *testing.T) {
	const path = "topology/clusters/ci.yaml"
	raw := []byte("name: ci\nid: 5\napi_hostname: api.example.com\nhosts: nowhere\nnode_pools: {a: {role: worker, nodes: {}}}\n")
	got, err := ClusterParts(path, raw, "id")
	if want := (Cluster{Name: "ci", ID: 5, Pools: []string{}, path: path}); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
	want := path + ":\n  - at '/hosts': expected array"
	if _, err := ClusterParts(path, raw, "id", "hosts"); err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

func TestClusterPartsRefusesANodeOfTwoPools(t *testing.T) {
	const path = "topology/clusters/ci.yaml"
	node := "{host: a, vcpu: 1, cpu_pool: shared, cpu_shares: 1, memory_mib: 1, storage_pool: vms, system_disk_gib: 1, ip_last_octet: 10}"
	pool := "{role: worker, nodes: {ci-1: " + node + "}}"
	raw := []byte("name: ci\nnode_pools:\n  a: " + pool + "\n  b: " + pool + "\n")
	want := path + ": duplicate node ci-1 in node_pools a and b"
	if _, err := ClusterParts(path, raw, "node_pools"); err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
	if _, err := ClusterParts(path, raw, "id"); err == nil || err.Error() != path+":\n  - at '': missing property 'id'" {
		t.Errorf("a missing named field: %v", err)
	}
}
