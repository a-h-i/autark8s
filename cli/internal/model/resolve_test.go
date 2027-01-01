// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/topology/topologytest"
)

const (
	prodFile     = "topology/clusters/prod.yaml"
	hostAFile    = "topology/hosts/a.yaml"
	ciSwitch     = "topology/vswitches/ingress.yaml"
	otherSwitch  = "topology/vswitches/storage.yaml"
	settingsFile = "autark8s.yaml"
)

// resolvable is a project whose cluster ci has a VM on host a and addresses on the vSwitch ingress, beside the cluster prod.
func resolvable(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for file, text := range map[string]string{
		settingsFile: "observability: { ingest: { cluster: prod } }\ndns: { infra: { zone: infra.example.com } }\nrepo: { url: \"ssh://git@github.com/o/p\" }\n",
		ciFile:       topologytest.Cluster(t, "name: ci\nid: 1\ntelemetry: { signals: [metrics, logs, audit] }\nnode_pools: { cps: { role: controlplane, nodes: { ci-1: { host: a } } } }\n"),
		prodFile:     topologytest.Cluster(t, "name: prod\nid: 2\ntelemetry: { signals: [logs] }\nnode_pools: { cps: { role: controlplane, nodes: { prod-1: { host: b, storage_pool: images } } } }\n"),
		hostAFile:    topologytest.Host(t, "name: a\naddress: 192.0.2.7\nstorage: { volume_groups: { vms: { on: disk } } }\n"),
		ciSwitch:     "name: ingress\nvlan: 4000\nsubnets:\n  - { ip: \"198.51.100.0\", mask: 29, gateway: \"198.51.100.1\" }\nclusters:\n  ci: { addresses: [{ ip: \"198.51.100.3\", prefix: 32 }] }\n",
		otherSwitch:  "name: storage\nvlan: 4001\nclusters:\n  prod: { addresses: [] }\n",
	} {
		writeFile(t, root, file, text)
	}
	return root
}

// edit replaces a text of a file, which holds it once.
func edit(t *testing.T, root, file, was, is string) {
	t.Helper()
	text := textOf(t, root, file)
	if strings.Count(text, was) != 1 {
		t.Fatalf("%s does not hold %q once:\n%s", file, was, text)
	}
	writeFile(t, root, file, strings.Replace(text, was, is, 1))
}

func resolveCI(root string) (*Resolved, *Project, error) {
	p := Open(root)
	c, err := p.Cluster("ci")
	if err != nil {
		return nil, p, err
	}
	used, err := c.Resolve()
	return used, p, err
}

func TestResolveGivesAClusterWithAllItRefersTo(t *testing.T) {
	root := resolvable(t)
	used, p, err := resolveCI(root)
	if err != nil {
		t.Fatal(err)
	}
	if used.Cluster.Name != "ci" || used.Cluster.ID != 1 || len(used.Cluster.Nodes) != 1 {
		t.Errorf("the cluster is %+v", used.Cluster)
	}
	if len(used.Hosts) != 1 || used.Hosts["a"].Address != "192.0.2.7" || used.Hosts["a"].Storage == nil {
		t.Errorf("the hosts are %+v", used.Hosts)
	}
	if want := []topology.AddressBlock{{IP: "198.51.100.3", Prefix: 32}}; !reflect.DeepEqual(used.Blocks, want) {
		t.Errorf("the address blocks are %+v, want %+v", used.Blocks, want)
	}
	if used.Settings.Ingest != (project.Ingest{Cluster: "prod"}) || used.Settings.DNS.Infra.Zone != "infra.example.com" || used.Settings.Repo.URL.String() != "ssh://git@github.com/o/p" {
		t.Errorf("the settings are %+v", used.Settings)
	}
	var others []string
	for _, c := range used.Clusters {
		signals, err := c.Signals()
		if err != nil {
			t.Fatal(err)
		}
		others = append(others, c.Name+" "+strings.Join(signals, ","))
	}
	if want := []string{"ci metrics,logs,audit", "prod logs"}; !slices.Equal(others, want) {
		t.Errorf("the clusters are %v, want %v", others, want)
	}
	if line := p.Elsewhere(); line != "" {
		t.Errorf("a sound project is warned about: %s", line)
	}
}

func TestResolveSeesWhatIsNotSavedYet(t *testing.T) {
	root := resolvable(t)
	before := files(t, root)
	p := Open(root)
	settings, err := p.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := settings.SetIngest(project.Ingest{Cluster: "ci"}); err != nil {
		t.Fatal(err)
	}
	c, err := p.Cluster("ci")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.RemoveSignals("audit"); err != nil {
		t.Fatal(err)
	}
	used, err := c.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	signals, err := used.Cluster.Signals()
	if err != nil || !slices.Equal(signals, []string{"metrics", "logs"}) || used.Settings.Ingest.Cluster != "ci" {
		t.Errorf("signals %v, %v; ingest %+v", signals, err, used.Settings.Ingest)
	}
	if !reflect.DeepEqual(files(t, root), before) {
		t.Error("Resolve wrote a file")
	}
}

func TestResolveRefusesAFaultInAnyFileItFollows(t *testing.T) {
	for name, c := range map[string]struct{ file, was, is, says string }{
		"an unknown setting":                      {settingsFile, "repo:", "repos: {}\nrepo:", "additional properties 'repos' not allowed"},
		"the DNS settings":                        {settingsFile, "zone: infra.example.com", "zone: 5", settingsFile + ":"},
		"a field of the cluster it does not read": {ciFile, "talos_version: v1.15.0", "talos_version: latest", ciFile + ":\n  - at '/talos_version'"},
		"an unknown field of the cluster":         {ciFile, "extensions:", "extension: x\nextensions:", "additional properties 'extension' not allowed"},
		"a VM on a host that is not listed":       {ciFile, "hosts: [a]", "hosts: [b]", ciFile + ": a VM is on a host that hosts does not list: ci-1 on a"},
		"a VM of a cluster that lists no host":    {ciFile, "hosts: [a]", "hosts: []", ciFile + ": a VM is on a host that hosts does not list: ci-1 on a"},
		"a listed host without a file":            {ciFile, "hosts: [a]", "hosts: [a, z]", "no host file for z: topology/hosts/z.yaml"},
		"an ID of another cluster":                {prodFile, "id: 2", "id: 1", ciFile + ": id 1 is also that of the cluster prod"},
		"the name of another cluster":             {prodFile, "name: prod", "name: other", prodFile + ": name is other, but the file is prod.yaml"},
		"the ID of another cluster":               {prodFile, "id: 2", "id: two", prodFile + ":\n  - at '/id'"},
		"the telemetry of another cluster":        {prodFile, "signals: [logs]", "signals: [log]", prodFile + ":\n  - at '/telemetry/signals/0'"},
		"a field of the host it does not read":    {hostAFile, "reserve_mib: 0", "reserve_mib: none", hostAFile + ":\n  - at '/reserve_mib'"},
		"an unknown field of the host":            {hostAFile, "reserve_mib: 0", "reserve_mib: 0\nreserve: 0", "additional properties 'reserve' not allowed"},
		"a subnet of its vSwitch":                 {ciSwitch, "mask: 29", "mask: wide", ciSwitch + ":\n  - at '/subnets/0/mask'"},
		"a VLAN of its vSwitch in another form":   {ciSwitch, "vlan: 4000", "vlan: 4e3", ciSwitch + ": "},
		"a subnet that is not a network":          {ciSwitch, `ip: "198.51.100.0", mask: 29`, `ip: "198.51.100.3", mask: 29`, ciSwitch + ": "},
		"the clusters of a vSwitch it may be on":  {otherSwitch, "prod: { addresses: [] }", "prod: {}", otherSwitch + ":\n  - at '/clusters/prod'"},
		"the cluster on two vSwitches":            {otherSwitch, "prod: { addresses: [] }", "ci: { addresses: [] }", "more than one vSwitch file"},
		"a value with a tag in another cluster":   {prodFile, "api_hostname: k8s.prod.infra.example.com", "api_hostname: !!binary aGk=", prodFile + ": line "},
		"another cluster's file of two documents": {prodFile, "node_pools:", "---\nnode_pools:", prodFile + ": expected one YAML document"},
	} {
		t.Run(name, func(t *testing.T) {
			root := resolvable(t)
			edit(t, root, c.file, c.was, c.is)
			if _, _, err := resolveCI(root); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("got %v, want a refusal with %q", err, c.says)
			}
		})
	}
}

func TestResolveWarnsOfWhatItDoesNotUse(t *testing.T) {
	for name, c := range map[string]struct{ file, was, is, names string }{
		"a field of another cluster":        {prodFile, "talos_version: v1.15.0", "talos_version: latest", prodFile},
		"a subnet of another vSwitch":       {otherSwitch, "clusters:", "subnets: [{ ip: x }]\nclusters:", otherSwitch},
		"the VLAN of another vSwitch":       {otherSwitch, "vlan: 4001", "vlan: none", otherSwitch},
		"a setting that no cluster's needs": {settingsFile, "repo:", "admins: 5\nrepo:", settingsFile},
	} {
		t.Run(name, func(t *testing.T) {
			root := resolvable(t)
			edit(t, root, c.file, c.was, c.is)
			_, p, err := resolveCI(root)
			if err != nil {
				t.Fatal(err)
			}
			if line := p.Elsewhere(); !strings.Contains(line, "warning: ") || !strings.Contains(line, c.names) {
				t.Errorf("warns %q, want %s named", line, c.names)
			}
		})
	}
}

func TestResolveTakesAClusterThatIsBeingTakenDown(t *testing.T) {
	root := resolvable(t)
	writeFile(t, root, ciFile, topologytest.Cluster(t, "name: ci\nid: 1\nhosts: []\nnode_pools: {}\n"))
	used, _, err := resolveCI(root)
	if err != nil || len(used.Hosts) != 0 || len(used.Cluster.Nodes) != 0 {
		t.Errorf("got %+v, %v", used, err)
	}
}

func TestAPlanMadeFromAFileThatChangedSinceIsRefused(t *testing.T) {
	for _, file := range []string{settingsFile, ciFile, prodFile, hostAFile, ciSwitch} {
		root := resolvable(t)
		used, _, err := resolveCI(root)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, root, file, textOf(t, root, file)+"# changed\n")
		if err := used.Files().Check(); err == nil || !strings.Contains(err.Error(), filepath.Base(file)) {
			t.Errorf("%s: %v", file, err)
		}
	}
	root := resolvable(t)
	used, _, err := resolveCI(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, hostAFile)); err != nil {
		t.Fatal(err)
	}
	if err := used.Files().Check(); err == nil {
		t.Error("a host's file that went is not noticed")
	}
}

func TestTheClustersOfAProjectAreMadeFromOneReadOfEachFile(t *testing.T) {
	root := resolvable(t)
	writeFile(t, root, "topology/hosts/b.yaml", topologytest.Host(t, "name: b\naddress: 192.0.2.8\n"))
	p := Open(root)
	ci, err := p.Cluster("ci")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ci.Resolve(); err != nil {
		t.Fatal(err)
	}
	edit(t, root, prodFile, "id: 2", "id: 7")
	edit(t, root, otherSwitch, "prod: { addresses: [] }", "prod: { addresses: [{ ip: \"203.0.113.3\", prefix: 32 }] }")

	prod, err := p.Cluster("prod")
	if err != nil {
		t.Fatal(err)
	}
	used, err := prod.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if used.Cluster.ID != 2 || len(used.Blocks) != 0 {
		t.Errorf("prod has the ID %d and the addresses %v, want those of the first read", used.Cluster.ID, used.Blocks)
	}
	refused(t, used.Files().Check(), "changed during operation")
}

func TestAClusterTakenAgainHasWhatWasSaved(t *testing.T) {
	root := resolvable(t)
	p := Open(root)
	ci, err := p.Cluster("ci")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ci.AddSignals("traces"); err != nil {
		t.Fatal(err)
	}
	if _, err := ci.Save(); err != nil {
		t.Fatal(err)
	}
	again, err := p.Cluster("ci")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(again.Topology()), textOf(t, root, ciFile); got != want {
		t.Errorf("got\n%s\nwant what is on the disk\n%s", got, want)
	}
}
