// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package check

import (
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology/topologytest"
)

func TestTopologySchemaListsEveryFailureWithTheNameFirstAndOnce(t *testing.T) {
	const two = "topology/hosts/atlas.yaml: name is Atlas, but the file is atlas.yaml: correct the one that is wrong\ntopology/hosts/atlas.yaml:\n  - at '': additional properties 'regoin' not allowed\n  - at '': missing property 'region'"
	const none = "topology/hosts/atlas.yaml: it has no name, and the file is atlas.yaml: add name: atlas\ntopology/hosts/atlas.yaml:\n  - at '': additional properties 'regoin' not allowed\n  - at '': missing property 'region'"
	const rest = "regoin: fsn1.hetzner\naddress: 192.0.2.1\nlibvirt_uri: qemu:///system\nreserve_mib: 0\ncpus: {exclusive: [], shared: [0]}\nhardware: {memory_mib: 1, uplink: {mac: '02:00:00:00:00:01'}}\n"
	for raw, want := range map[string]string{"name: Atlas\n" + rest: two, rest: none} {
		root := t.TempDir()
		path := filepath.Join(root, "topology/hosts/atlas.yaml")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		results, err := Run(t.Context(), tool.Plain(root), release.GitHub{}, Options{Only: []string{"topology-schema"}})
		if err != nil || len(results) != 1 || results[0].Passed || results[0].Output != want {
			t.Errorf("got %+v, %v\nwant %q", results, err, want)
		}
	}
}

func TestTopologySchemaListsTheFaultsBetweenTheFilesAfterThoseInOne(t *testing.T) {
	atlas := topologytest.Host(t, "name: atlas\nhardware: {memory_mib: 1, uplink: {mac: '02:00:00:00:00:01'}}\n")
	vswitch := func(name, vlan, clusters string) string {
		return "name: " + name + "\nvlan: " + vlan + "\nclusters: {" + clusters + "}\n"
	}
	cluster := func(name, hosts string) string {
		return topologytest.Cluster(t, "name: "+name+"\nid: 7\nhosts: ["+hosts+"]\nnode_pools: {cps: {role: controlplane, nodes: {"+name+"-1: {host: atlas}}}}\n")
	}
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"nothing wrong": {},
		"an id twice, a host without a file, a cluster on two vSwitches and a VLAN twice": {
			map[string]string{
				"topology/clusters/green.yaml": cluster("green", "atlas, gone"),
				"topology/vswitches/one.yaml":  vswitch("one", "4001", "blue: {addresses: []}"),
				"topology/vswitches/two.yaml":  vswitch("two", "4001", "blue: {addresses: []}"),
			},
			"topology/clusters/blue.yaml: id 7 is also that of the cluster green\n" +
				"topology/clusters/blue.yaml: cluster blue is in more than one vSwitch file: one, two\n" +
				"topology/clusters/green.yaml: no host file for gone: topology/hosts/gone.yaml\n" +
				"topology/clusters/green.yaml: id 7 is also that of the cluster blue\n" +
				"topology/vswitches/two.yaml: VLAN 4001 already belongs to one",
		},
		"a refused file is compared with none": {
			map[string]string{"topology/clusters/green.yaml": cluster("green", "gone") + "extra: 1\n"},
			"topology/clusters/green.yaml:\n  - at '': additional properties 'extra' not allowed",
		},
		"a refused host file is still the host's file": {
			map[string]string{"topology/hosts/atlas.yaml": atlas + "regoin: x\n"},
			"topology/hosts/atlas.yaml:\n  - at '': additional properties 'regoin' not allowed",
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			files := map[string]string{"topology/hosts/atlas.yaml": atlas, "topology/clusters/blue.yaml": cluster("blue", "atlas")}
			maps.Copy(files, c.files)
			for rel, text := range files {
				path := filepath.Join(root, rel)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			results, err := Run(t.Context(), tool.Plain(root), release.GitHub{}, Options{Only: []string{"topology-schema"}})
			if err != nil || len(results) != 1 || results[0].Passed != (c.want == "") || results[0].Output != c.want {
				t.Errorf("got %+v, %v\nwant %q", results, err, c.want)
			}
		})
	}
}

func TestTopologySchemaRefusesAFolderNamedLikeAHostsFile(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "topology/hosts/atlas.yaml"), 0o755); err != nil {
		t.Fatal(err)
	}
	results, err := Run(t.Context(), tool.Plain(root), release.GitHub{}, Options{Only: []string{"topology-schema"}})
	if err != nil || len(results) != 1 || results[0].Passed || results[0].Output != "topology/hosts/atlas.yaml: expected a regular file" {
		t.Errorf("got %+v, %v", results, err)
	}
}
