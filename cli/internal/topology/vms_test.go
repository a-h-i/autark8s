// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"fmt"
	"slices"
	"testing"
)

// vmLines is each fault with whom it stops.
func vmLines(faults []*VMFault) []string {
	var lines []string
	for _, f := range faults {
		lines = append(lines, fmt.Sprintf("%s | hosts %v | clusters %v", f, f.Hosts, f.Clusters))
	}
	return lines
}

func TestCheckVMsGivesEachFaultWithWhomItStops(t *testing.T) {
	host := func(name string) Host {
		return Host{Name: name, LibvirtURI: "qemu+ssh://root@" + name + "/system", CPUs: CPUs{Exclusive: []int{0, 1}, Shared: []int{2}}, VolumeGroups: []string{"vms"}}
	}
	vm := func(name, on string) Node { return Node{Name: name, Host: on, VCPUs: 2, StoragePool: "vms"} }
	pinned := func(name, on string) Node {
		n := vm(name, on)
		n.ExclusiveCPUs = true
		return n
	}
	cluster := func(name string, nodes ...Node) Cluster {
		c := Cluster{Name: name, Nodes: nodes}
		for _, n := range nodes {
			if !slices.Contains(c.Hosts, n.Host) {
				c.Hosts = append(c.Hosts, n.Host)
			}
		}
		return c
	}
	joined := []VSwitch{{Name: "v", Clusters: map[string]bool{"blue": true}}}
	a, b := host("a"), host("b")
	overlapping := a
	overlapping.CPUs.Shared = []int{1, 2, 0}
	copied := b
	copied.LibvirtURI = a.LibvirtURI
	disks := vm("w", "a")
	disks.StoragePool, disks.DataDisks = "images", []DataDisk{{Key: "logs", Pool: "fast"}, {Key: "data", Pool: "vms"}}

	lost := vm("cp", "a")
	lost.StoragePool = "vsm"

	for name, c := range map[string]struct {
		hosts    []Host
		clusters []Cluster
		switches []VSwitch
		unread   bool
		want     []string
	}{
		"no fault": {
			[]Host{a, b}, []Cluster{cluster("blue", pinned("cp", "a"), vm("w", "b")), cluster("green", vm("w", "a"))}, joined, false, nil,
		},
		"more exclusive vCPUs than exclusive cores, over two VMs": {
			[]Host{a}, []Cluster{cluster("blue", pinned("cp", "a"), pinned("w", "a"))}, nil, false,
			[]string{"topology/clusters/blue.yaml: 4 exclusive vCPUs on the host a, which has 2 exclusive cores | hosts [a] | clusters [blue]"},
		},
		"a core that is exclusive and shared stops the clusters with a VM there": {
			[]Host{overlapping, b}, []Cluster{cluster("blue", vm("cp", "a")), cluster("green", vm("w", "b"))}, nil, false,
			[]string{"topology/hosts/a.yaml: cpus.exclusive and cpus.shared both list 0, 1 | hosts [a] | clusters [blue]"},
		},
		"a data disk in a pool the host lacks": {
			[]Host{a}, []Cluster{cluster("blue", disks)}, nil, false,
			[]string{"topology/clusters/blue.yaml: the VM w has its data disk logs in the storage pool fast, which the host a does not have | hosts [a] | clusters [blue]"},
		},
		"a system disk in a pool the host lacks": {
			[]Host{a}, []Cluster{cluster("blue", lost)}, nil, false,
			[]string{"topology/clusters/blue.yaml: the VM cp has its system disk in the storage pool vsm, which the host a does not have | hosts [a] | clusters [blue]"},
		},
		"VMs on two hosts and no vSwitch": {
			[]Host{a, b}, []Cluster{cluster("green", vm("cp", "b"), vm("w", "a"))}, joined, false,
			[]string{"topology/clusters/green.yaml: VMs on the hosts a and b, and no vSwitch lists the cluster, so they can't reach each other | hosts [a b] | clusters [green]"},
		},
		"two hosts listed with the VMs on one": {
			[]Host{a, b}, []Cluster{{Name: "green", Hosts: []string{"a", "b"}, Nodes: []Node{vm("cp", "a")}}}, nil, false, nil,
		},
		"a vSwitch file that could not be read says nothing of who is on none": {
			[]Host{a, b}, []Cluster{cluster("green", vm("cp", "a"), vm("w", "b"))}, nil, true, nil,
		},
		"one libvirt_uri on two hosts, but no cluster without VMs is stopped": {
			[]Host{a, copied}, []Cluster{cluster("blue", vm("cp", "b")), {Name: "gone", Hosts: []string{"a"}}}, nil, false,
			[]string{"topology/hosts/b.yaml: libvirt_uri qemu+ssh://root@a/system is also that of the host a in topology/hosts/a.yaml | hosts [a b] | clusters [blue]"},
		},
		"exclusive VMs of two clusters on one host": {
			[]Host{a}, []Cluster{cluster("blue", pinned("cp", "a")), cluster("green", pinned("cp", "a")), cluster("red", vm("w", "a"))}, nil, false,
			[]string{"topology/hosts/a.yaml: the clusters blue and green have exclusive VMs here, which would be pinned to the same cores: set cpu_pool: shared in all but one | hosts [a] | clusters [blue green]"},
		},
		"a host that is not given is not judged": {
			nil, []Cluster{cluster("blue", pinned("cp", "a"))}, nil, false, nil,
		},
	} {
		if got := vmLines(CheckVMs(c.hosts, c.clusters, c.switches, !c.unread)); !slices.Equal(got, c.want) {
			t.Errorf("%s: got\n%q\nwant\n%q", name, got, c.want)
		}
	}
}
