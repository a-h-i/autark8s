// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"bytes"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
	"text/template"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// misread are texts that YAML takes for something else when they stand unquoted.
var misread = []string{"true", "false", "null", "123", "1.10", "a:", "::1", "2001:db8::"}

func plainHost() Host {
	return Host{Name: "host-1", Region: "fsn1.hetzner", Address: "192.0.2.1", CPUs: []int{0}, Hardware: Hardware{
		MemoryMiB: 65536,
		Uplink:    Uplink{MAC: "00:00:5e:00:53:54", Prefix: 24, Gateway: "192.0.2.254"},
		Drives:    []Drive{{ID: "nvme-1", CapacityGiB: 512, Type: "nvme", Model: "model"}},
	}}
}

func plainCluster() Cluster {
	c := goodCluster()
	c.ID, c.Issuers = 1, []string{"company-ca"}
	return c
}

func plainVSwitch() VSwitch {
	mask := 29
	return VSwitch{Name: "one", VLAN: 4000, Clusters: []string{"ci"}, Subnets: []topology.Subnet{{IP: "192.0.2.0", Mask: &mask, Gateway: "192.0.2.1"}}}
}

func plainFolder() KubernetesFolder {
	return KubernetesFolder{Cluster: "ci", ID: 1, Artifact: "oci://ghcr.io/a-h-i/autark8s/kubernetes", Tag: "v0.1.0", Digest: "sha256:" + strings.Repeat("ab", 32)}
}

func rendered(t *testing.T, starter *template.Template, data any) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := starter.Execute(&out, data); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// folderFile is the file of the cluster's Kubernetes folder that ends in name.
func folderFile(t *testing.T, k KubernetesFolder, name string) []byte {
	t.Helper()
	for _, f := range k.files(t.TempDir()) {
		if strings.HasSuffix(f.path, name) {
			var out bytes.Buffer
			if err := f.set.ExecuteTemplate(&out, f.name, k); err != nil {
				t.Fatal(err)
			}
			return out.Bytes()
		}
	}
	t.Fatalf("no file %s", name)
	return nil
}

// nodesAt are the nodes at path in every document of raw; the path "key:" takes a mapping's first key.
func nodesAt(t *testing.T, raw []byte, path string) []*yaml.Node {
	t.Helper()
	var found []*yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	for {
		var doc yaml.Node
		if err := decoder.Decode(&doc); errors.Is(err, io.EOF) {
			return found
		} else if err != nil {
			t.Errorf("not YAML: %v\n%s", err, raw)
			return found
		}
		at := doc.Content[0]
		for _, part := range strings.Split(path, "/") {
			at = child(at, part)
			if at == nil {
				break
			}
		}
		if at != nil {
			found = append(found, at)
		}
	}
}

func child(node *yaml.Node, part string) *yaml.Node {
	switch {
	case node.Kind == yaml.SequenceNode:
		if i, err := strconv.Atoi(part); err == nil && i < len(node.Content) {
			return node.Content[i]
		}
	case node.Kind == yaml.MappingNode && part == "key:":
		return node.Content[0]
	case node.Kind == yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value == part || part == "*" {
				return node.Content[i+1]
			}
		}
	}
	return nil
}

func TestTheStartersWriteATextAsAString(t *testing.T) {
	host := func(change func(*Host, string)) func(*testing.T, string) []byte {
		return func(t *testing.T, v string) []byte {
			h := plainHost()
			change(&h, v)
			return rendered(t, hostTemplate, h)
		}
	}
	cluster := func(change func(*Cluster, string)) func(*testing.T, string) []byte {
		return func(t *testing.T, v string) []byte {
			c := plainCluster()
			change(&c, v)
			return rendered(t, clusterTemplate, c)
		}
	}
	vswitch := func(change func(*VSwitch, string)) func(*testing.T, string) []byte {
		return func(t *testing.T, v string) []byte {
			s := plainVSwitch()
			change(&s, v)
			return rendered(t, vswitchTemplate, s)
		}
	}
	folder := func(file string, change func(*KubernetesFolder, string)) func(*testing.T, string) []byte {
		return func(t *testing.T, v string) []byte {
			k := plainFolder()
			change(&k, v)
			return folderFile(t, k, file)
		}
	}
	const node = "node_pools/controlplane/nodes/*/"
	for _, place := range []struct {
		name, path string
		write      func(*testing.T, string) []byte
	}{
		{"a host's name", "name", host(func(h *Host, v string) { h.Name = v })},
		{"a host's region", "region", host(func(h *Host, v string) { h.Region = v })},
		{"a host's address", "address", host(func(h *Host, v string) { h.Address = v })},
		{"an uplink's gateway", "hardware/uplink/gateway", host(func(h *Host, v string) { h.Hardware.Uplink.Gateway = v })},
		{"a drive's ID", "hardware/drives/0/id", host(func(h *Host, v string) { h.Hardware.Drives[0].ID = v })},
		{"an uplink's MAC", "hardware/uplink/mac", host(func(h *Host, v string) { h.Hardware.Uplink.MAC = v })},
		{"a drive's model", "hardware/drives/0/model", host(func(h *Host, v string) { h.Hardware.Drives[0].Model = v })},
		{"a cluster's name", "name", cluster(func(c *Cluster, v string) { c.Name = v })},
		{"a Talos version", "talos_version", cluster(func(c *Cluster, v string) { c.TalosVersion = v })},
		{"a Kubernetes version", "kubernetes_version", cluster(func(c *Cluster, v string) { c.KubernetesVersion = v })},
		{"an API's host name", "api_hostname", cluster(func(c *Cluster, v string) { c.APIHostname = v })},
		{"a cluster's host", "hosts/0", cluster(func(c *Cluster, v string) { c.Hosts = []string{v} })},
		{"a cluster's issuer", "certificates/issuers/0", cluster(func(c *Cluster, v string) { c.Issuers = []string{v} })},
		{"a node's host", node + "host", cluster(func(c *Cluster, v string) { c.Hosts = []string{v} })},
		{"a volume group", node + "storage_pool", cluster(func(c *Cluster, v string) { c.StoragePool = v })},
		{"a vSwitch's name", "name", vswitch(func(s *VSwitch, v string) { s.Name = v })},
		{"a subnet", "subnets/0/ip", vswitch(func(s *VSwitch, v string) { s.Subnets[0].IP = v })},
		{"a gateway", "subnets/0/gateway", vswitch(func(s *VSwitch, v string) { s.Subnets[0].Gateway = v })},
		{"a vSwitch's cluster", "clusters/key:", vswitch(func(s *VSwitch, v string) { s.Clusters = []string{v} })},
		{"the platform's artifact", "spec/url", folder("ci.autark8s.yaml", func(k *KubernetesFolder, v string) { k.Artifact = v })},
		{"a release's tag", "spec/ref/tag", folder("ci.autark8s.yaml", func(k *KubernetesFolder, v string) { k.Tag = v })},
		{"a release's digest", "spec/ref/digest", folder("ci.autark8s.yaml", func(k *KubernetesFolder, v string) { k.Digest = v })},
		{"Cilium's cluster name", "cluster/name", folder("values.yaml", func(k *KubernetesFolder, v string) { k.Cluster = v })},
	} {
		for _, v := range misread {
			t.Run(place.name+" "+v, func(t *testing.T) {
				found := nodesAt(t, place.write(t, v), place.path)
				if len(found) != 1 || found[0].Kind != yaml.ScalarNode || found[0].Tag != "!!str" || found[0].Value != v {
					var got []string
					for _, n := range found {
						got = append(got, n.Tag+" "+n.Value)
					}
					t.Errorf("at %s: %q, want the string %q", place.path, got, v)
				}
			})
		}
	}
}

func TestTheStartersPassTheirSchemas(t *testing.T) {
	check := func(t *testing.T, folder, name string, raw []byte) {
		t.Helper()
		if _, err := topology.Validate("topology/"+folder+"/"+name+".yaml", raw); err != nil {
			t.Error(err)
		}
	}
	for _, name := range []string{"", "true", "false", "null"} {
		host, cluster, vswitch := plainHost(), plainCluster(), plainVSwitch()
		if name != "" {
			host.Name, cluster.Name, cluster.Hosts, vswitch.Name, vswitch.Clusters = name, name, []string{name}, name, []string{name}
		}
		check(t, "hosts", host.Name, rendered(t, hostTemplate, host))
		check(t, "clusters", cluster.Name, rendered(t, clusterTemplate, cluster))
		check(t, "vswitches", vswitch.Name, rendered(t, vswitchTemplate, vswitch))
	}
	numbered := plainCluster()
	numbered.Issuers = []string{"123"}
	if _, err := topology.ParseCluster("topology/clusters/ci.yaml", rendered(t, clusterTemplate, numbered)); err != nil {
		t.Error(err)
	}
}
