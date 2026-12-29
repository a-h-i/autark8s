// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// projectWithHost returns a project whose host-1 has the volume groups vms and data.
func projectWithHost(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	host := "name: host-1\nstorage:\n  volume_groups:\n    vms: { on: a }\n    data: { on: b }\n"
	if err := writeNew(filepath.Join(root, "topology", "hosts", "host-1.yaml"), []byte(host)); err != nil {
		t.Fatal(err)
	}
	return root
}

func goodCluster() Cluster {
	return Cluster{
		Name: "ci", Data: "internal", TalosVersion: DefaultTalosVersion, KubernetesVersion: DefaultKubernetesVersion,
		APIHostname: "k8s.ci.infra.example.com", Hosts: []string{"host-1"}, StoragePool: "vms",
	}
}

func TestAClustersTopologyFileWritesOneControlPlaneOnTheFirstHost(t *testing.T) {
	root := projectWithHost(t)
	path, err := addTopology(root, goodCluster())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Name      string   `yaml:"name"`
		ID        int      `yaml:"id"`
		Hosts     []string `yaml:"hosts"`
		Telemetry struct {
			Signals []string `yaml:"signals"`
		} `yaml:"telemetry"`
		NodePools map[string]struct {
			Role  string `yaml:"role"`
			Nodes map[string]struct {
				Host        string `yaml:"host"`
				StoragePool string `yaml:"storage_pool"`
			} `yaml:"nodes"`
		} `yaml:"node_pools"`
	}
	if err := yaml.Unmarshal(raw, &got); err != nil {
		t.Fatalf("not YAML: %v\n%s", err, raw)
	}
	node := got.NodePools["controlplane"].Nodes["ci-cp-1"]
	if got.Name != "ci" || got.ID != 1 || len(got.Hosts) != 1 || got.NodePools["controlplane"].Role != "controlplane" ||
		node.Host != "host-1" || node.StoragePool != "vms" || !slices.Equal(got.Telemetry.Signals, []string{"metrics", "logs", "audit"}) {
		t.Errorf("unexpected file:\n%s", raw)
	}
}

func TestAClustersTopologyFileTakesTheLowestFreeID(t *testing.T) {
	root := projectWithHost(t)
	for _, c := range []struct {
		name string
		id   int
	}{{"a", 1}, {"b", 3}} {
		cluster := goodCluster()
		cluster.Name, cluster.ID = c.name, c.id
		if _, err := addTopology(root, cluster); err != nil {
			t.Fatal(err)
		}
	}
	path, err := addTopology(root, goodCluster())
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(path); !strings.Contains(string(raw), "\nid: 2\n") {
		t.Errorf("want id 2 in:\n%s", raw)
	}
}

func TestAClustersTopologyFileRefusesWhatWouldNotWork(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*Cluster)
		want   string
	}{
		"a host the project lacks":       {func(c *Cluster) { c.Hosts = []string{"host-9"} }, "no host file for host-9"},
		"a second host it lacks":         {func(c *Cluster) { c.Hosts = []string{"host-1", "host-9"} }, "no host file for host-9"},
		"a host named twice":             {func(c *Cluster) { c.Hosts = []string{"host-1", "host-1"} }, "host host-1 is named twice"},
		"a host's name with a slash":     {func(c *Cluster) { c.Hosts = []string{"../x"} }, `"../x" is not a host's name`},
		"no host":                        {func(c *Cluster) { c.Hosts = nil }, "a cluster needs at least one host"},
		"a volume group the host lacks":  {func(c *Cluster) { c.StoragePool = "fast" }, "host host-1 has no volume group fast (it has: data, vms)"},
		"no volume group":                {func(c *Cluster) { c.StoragePool = "" }, "storage pool is empty"},
		"an ID another cluster has":      {func(c *Cluster) { c.ID = 5 }, "id 5 is cluster other's"},
		"an ID above the range":          {func(c *Cluster) { c.ID = 128 }, "id 128: must be 1 to 127"},
		"a data class nobody defined":    {func(c *Cluster) { c.Data = "secret" }, `data "secret": must be internal or customer`},
		"a Talos version without the v":  {func(c *Cluster) { c.TalosVersion = "1.14.7" }, `Talos version "1.14.7": must look like v1.2.3`},
		"a Kubernetes version with no v": {func(c *Cluster) { c.KubernetesVersion = "1.37.4" }, `Kubernetes version "1.37.4": must look like v1.2.3`},
		"an API name that is no name":    {func(c *Cluster) { c.APIHostname = "not a name" }, `API host name "not a name" is not a host name`},
		"a name with a capital":          {func(c *Cluster) { c.Name = "CI" }, `"CI" is not a cluster's name: lower-case letters, digits and dashes, starting with a letter`},
	} {
		root := projectWithHost(t)
		other := goodCluster()
		other.Name, other.ID = "other", 5
		if _, err := addTopology(root, other); err != nil {
			t.Fatal(err)
		}
		c := goodCluster()
		tc.change(&c)
		if _, err := addTopology(root, c); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
		if entries, _ := os.ReadDir(filepath.Join(root, "topology", "clusters")); len(entries) != 1 {
			t.Errorf("%s: wrote a file", name)
		}
	}
}

func TestAClustersTopologyFileIsNotWrittenOverAnExistingOne(t *testing.T) {
	root := projectWithHost(t)
	if _, err := addTopology(root, goodCluster()); err != nil {
		t.Fatal(err)
	}
	second := goodCluster()
	second.ID = 9
	if _, err := addTopology(root, second); !errors.Is(err, ErrExists) {
		t.Fatalf("got %v, want ErrExists", err)
	}
}
