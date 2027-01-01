// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// imagesPool is the storage pool every host has beside its volume groups.
const imagesPool = "images"

// VMFault is a fault in where the clusters' VMs are, with whom it stops.
type VMFault struct {
	Path     string   // the file it is reported under, relative to the project
	Hosts    []string // a playbook command that acts on one of them is refused
	Clusters []string // a sync or an add of one of them is refused
	message  string
}

func (f *VMFault) Error() string { return f.Path + ": " + f.message }

// CheckVMs gives every fault between the clusters' VMs and the hosts, where each file given has none of its own. A VM on a host that
// is not given is not judged; without switchesRead, which says all vSwitches are given, no cluster is said to be on none.
func CheckVMs(hosts []Host, clusters []Cluster, switches []VSwitch, switchesRead bool) []*VMFault {
	var faults []*VMFault
	for _, h := range hosts {
		faults = append(faults, checkCores(h, clusters)...)
		faults = append(faults, checkPools(h, clusters)...)
	}
	if switchesRead {
		faults = append(faults, checkJoined(clusters, switches)...)
	}
	return append(faults, checkServers(hosts, clusters)...)
}

// checkCores refuses a core that is exclusive and shared, and exclusive vCPUs that the host's exclusive cores can't hold alone.
func checkCores(h Host, clusters []Cluster) []*VMFault {
	var faults []*VMFault
	var using []string
	pinned := Pinned(h.Name, clusters)
	for _, c := range clusters {
		vcpus, used := 0, false
		for _, n := range c.Nodes {
			if n.Host != h.Name {
				continue
			}
			used = true
			if n.ExclusiveCPUs {
				vcpus += n.VCPUs
			}
		}
		if used {
			using = append(using, c.Name)
		}
		if vcpus == 0 {
			continue
		}
		if cores := len(h.CPUs.Exclusive); vcpus > cores {
			faults = append(faults, &VMFault{
				Path: filepath.ToSlash(ClusterFile("", c.Name)), Hosts: []string{h.Name}, Clusters: []string{c.Name},
				message: fmt.Sprintf("%d exclusive vCPUs on the host %s, which has %d exclusive cores", vcpus, h.Name, cores),
			})
		}
	}
	var both []string
	for _, core := range h.CPUs.Exclusive {
		if slices.Contains(h.CPUs.Shared, core) {
			both = append(both, strconv.Itoa(core))
		}
	}
	path := filepath.ToSlash(HostFile("", h.Name))
	if len(both) > 0 {
		faults = append(faults, &VMFault{
			Path: path, Hosts: []string{h.Name}, Clusters: using,
			message: "cpus.exclusive and cpus.shared both list " + strings.Join(both, ", "),
		})
	}
	if len(pinned) > 1 {
		faults = append(faults, &VMFault{
			Path: path, Hosts: []string{h.Name}, Clusters: pinned,
			message: fmt.Sprintf("the clusters %s have exclusive VMs here, which would be pinned to the same cores: set cpu_pool: shared in all but one", strings.Join(pinned, " and ")),
		})
	}
	return faults
}

// Pinned is the clusters with an exclusive VM on the host, which can share it with no other cluster that has one.
func Pinned(host string, clusters []Cluster) []string {
	var pinned []string
	for _, c := range clusters {
		if slices.ContainsFunc(c.Nodes, func(n Node) bool { return n.Host == host && n.ExclusiveCPUs }) {
			pinned = append(pinned, c.Name)
		}
	}
	return pinned
}

// checkPools refuses a VM's disk in a storage pool that its host does not have.
func checkPools(h Host, clusters []Cluster) []*VMFault {
	pools := append([]string{imagesPool}, h.VolumeGroups...)
	var faults []*VMFault
	for _, c := range clusters {
		for _, n := range c.Nodes {
			if n.Host != h.Name {
				continue
			}
			check := func(disk, pool string) {
				if !slices.Contains(pools, pool) {
					faults = append(faults, &VMFault{
						Path: filepath.ToSlash(ClusterFile("", c.Name)), Hosts: []string{h.Name}, Clusters: []string{c.Name},
						message: fmt.Sprintf("the VM %s has its %s in the storage pool %s, which the host %s does not have", n.Name, disk, pool, h.Name),
					})
				}
			}
			check("system disk", n.StoragePool)
			for _, d := range n.DataDisks {
				check("data disk "+d.Key, d.Pool)
			}
		}
	}
	return faults
}

// checkJoined refuses a cluster with VMs on two hosts that no vSwitch joins.
func checkJoined(clusters []Cluster, switches []VSwitch) []*VMFault {
	var faults []*VMFault
	for _, c := range clusters {
		var hosts []string
		for _, n := range c.Nodes {
			hosts = append(hosts, n.Host)
		}
		slices.Sort(hosts)
		hosts = slices.Compact(hosts)
		if len(hosts) < 2 || len(SwitchesListing(switches, c.Name)) > 0 {
			continue
		}
		faults = append(faults, &VMFault{
			Path: filepath.ToSlash(ClusterFile("", c.Name)), Hosts: hosts, Clusters: []string{c.Name},
			message: fmt.Sprintf("VMs on the hosts %s, and no vSwitch lists the cluster, so they can't reach each other", strings.Join(hosts, " and ")),
		})
	}
	return faults
}

// checkServers refuses a libvirt_uri that two hosts have, as the VMs of both would be made on one server.
func checkServers(hosts []Host, clusters []Cluster) []*VMFault {
	var faults []*VMFault
	first := map[string]string{}
	for _, h := range hosts {
		other, taken := first[h.LibvirtURI]
		if !taken {
			first[h.LibvirtURI] = h.Name
			continue
		}
		var listing []string
		for _, c := range clusters {
			// A cluster without VMs is being taken down.
			if len(c.Nodes) > 0 && (slices.Contains(c.Hosts, h.Name) || slices.Contains(c.Hosts, other)) {
				listing = append(listing, c.Name)
			}
		}
		faults = append(faults, &VMFault{
			Path: filepath.ToSlash(HostFile("", h.Name)), Hosts: []string{other, h.Name}, Clusters: listing,
			message: fmt.Sprintf("libvirt_uri %s is also that of the host %s in %s", h.LibvirtURI, other, filepath.ToSlash(HostFile("", other))),
		})
	}
	return faults
}
