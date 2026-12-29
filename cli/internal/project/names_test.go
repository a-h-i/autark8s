// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"bytes"
	"context"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func TestReadSwitchRefusesAWrongName(t *testing.T) {
	root := t.TempDir()
	if _, err := ReadSwitch(root, "Blue"); err == nil || err.Error() != `"Blue" is not a vSwitch's name: lower-case letters, digits and dashes, starting with a letter` {
		t.Errorf("no file: %v", err)
	}
	if err := writeNew(topology.VSwitchFile(root, "Blue"), []byte("name: [")); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSwitch(root, "Blue"); err == nil || err.Error() != `"Blue" is not a vSwitch's name: lower-case letters, digits and dashes, starting with a letter` {
		t.Errorf("no YAML: %v", err)
	}
	if err := writeNew(topology.VSwitchFile(root, "blue"), []byte("name: red\nclusters: {}\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSwitch(root, "blue"); err == nil || err.Error() != "topology/vswitches/blue.yaml: name is red, but the file is blue.yaml: correct the one that is wrong" {
		t.Errorf("another name: %v", err)
	}
}

// A vSwitch file that has no part in the new cluster stops it before an artifact is verified, so before any secret.
func TestAddClusterRefusesAWrongVSwitchFileBeforeItVerifiesTheModules(t *testing.T) {
	root := clusterProject(t)
	if err := writeNew(filepath.Join(root, "topology/vswitches/old.yaml"), []byte("name: other\nclusters: {}\n")); err != nil {
		t.Fatal(err)
	}
	before := tree(t, root)
	c := newCluster("ci", bucketA)
	c.Tofu.Modules = release.ModuleArtifact + "?tag=v0.1.0"
	_, err := AddCluster(context.Background(), envOf(t, root), c, noVerifier{}, entailsNothing)
	if want := "topology/vswitches/old.yaml: name is other, but the file is old.yaml: correct the one that is wrong"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
	if !maps.Equal(before, tree(t, root)) {
		t.Error("the project changed")
	}
}

func TestAddLGTMRefusesAWrongNameInAnyClusterBeforeItsFirstWrite(t *testing.T) {
	root := clusterWithLayers(t, editedKustomization)
	if err := writeNew(filepath.Join(root, "kubernetes", "a", "apps", "kustomization.yaml"), []byte("apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: []\n")); err != nil {
		t.Fatal(err)
	}
	statesIngest(t, root, Ingest{Cluster: "a"})
	if err := writeNew(filepath.Join(root, "topology/clusters/old.yaml"), []byte("name: other\n")); err != nil {
		t.Fatal(err)
	}
	before := tree(t, root)
	_, err := AddComponent(root, "a", "app:lgtm")
	if want := "topology/clusters/old.yaml: name is other, but the file is old.yaml: correct the one that is wrong"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
	if !maps.Equal(before, tree(t, root)) {
		t.Error("the project changed")
	}
}

func TestTheStartersWriteANameThatYAMLReadsAsAString(t *testing.T) {
	for _, name := range []string{"true", "false", "null"} {
		root := t.TempDir()
		var host, cluster bytes.Buffer
		if err := hostTemplate.Execute(&host, Host{Name: name, Region: "fsn1.hetzner", Address: "192.0.2.1", CPUs: []int{0}, Hardware: Hardware{MemoryMiB: 65536}}); err != nil {
			t.Fatal(err)
		}
		c := goodCluster()
		c.Name, c.ID, c.Hosts = name, 1, []string{name}
		if err := clusterTemplate.Execute(&cluster, c); err != nil {
			t.Fatal(err)
		}
		if err := writeNew(topology.ClusterFile(root, name), cluster.Bytes()); err != nil {
			t.Fatal(err)
		}
		vswitch, err := AddVSwitch(root, VSwitch{Name: name, Clusters: []string{name}})
		if err != nil {
			t.Fatal(err)
		}
		written, err := os.ReadFile(vswitch)
		if err != nil {
			t.Fatal(err)
		}
		for folder, raw := range map[string][]byte{"hosts": host.Bytes(), "clusters": cluster.Bytes(), "vswitches": written} {
			doc, err := topology.Validate("topology/"+folder+"/"+name+".yaml", raw)
			if err != nil {
				t.Errorf("%s: %v", folder, err)
			} else if hosts, ok := doc["hosts"].([]any); ok && hosts[0] != any(name) {
				t.Errorf("the cluster's hosts: %#v", hosts)
			}
		}
	}
}
