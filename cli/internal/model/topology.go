// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Topology is what all topology files of a project state. It is read, never changed.
type Topology struct {
	// Hosts are the data of each host's file, by the host's name.
	Hosts map[string]map[string]any
	// Clusters and VSwitches are sorted by name.
	Clusters  []topology.Cluster
	VSwitches []topology.VSwitch
}

// listing is the names of the project's hosts, clusters and vSwitches, by the folder of their files.
type listing map[string][]string

func (p *Project) listing() (listing, error) {
	names := listing{}
	for folder, list := range map[string]func() ([]string, error){"hosts": p.Hosts, "clusters": p.Clusters, "vswitches": p.VSwitches} {
		var err error
		if names[folder], err = list(); err != nil {
			return nil, err
		}
	}
	return names, nil
}

// Unchanged refuses when a file that was read is no longer what it was, or, after Topology, when topology/ has other files.
func (p *Project) Unchanged() error {
	changed := []error{p.read.Check()}
	if p.settings != nil {
		changed = append(changed, p.settings.checkUnchanged())
	}
	for _, h := range p.hosts {
		changed = append(changed, h.Check())
	}
	if p.listed != nil {
		now, err := p.listing()
		changed = append(changed, err)
		for _, folder := range slices.Sorted(maps.Keys(now)) {
			if !slices.Equal(now[folder], p.listed[folder]) {
				changed = append(changed, fmt.Errorf("topology/%s has other files than were read", folder))
			}
		}
	}
	return errors.Join(changed...)
}

// vmHostFields are the fields of a host file that the rules on the VMs use.
var vmHostFields = []string{"address", "libvirt_uri", "cpus", "storage"}

// Topology reads every topology file for a command that acts on the hosts acted, and, with writesPeers, writes their API peers'
// addresses to them. It refuses a fault in a file, one between the files, and one of the VMs or an address or ip_last_octet used
// twice where the command uses it; elsewhere such a fault is a warning.
func (p *Project) Topology(acted []string, writesPeers bool) (*Topology, error) {
	names, err := p.listing()
	if err != nil {
		return nil, err
	}
	p.listed = names
	hosts := names["hosts"]
	t := &Topology{Hosts: map[string]map[string]any{}}
	var stated []topology.Host
	for _, name := range hosts {
		h, err := p.Host(name)
		if err != nil {
			return nil, err
		}
		if t.Hosts[name], err = topology.Validate(h.rel, h.now); err != nil {
			return nil, err
		}
		host, err := topology.HostParts(h.rel, h.now, vmHostFields...)
		if err != nil {
			return nil, err
		}
		stated = append(stated, host)
	}
	for _, name := range names["clusters"] {
		c, err := p.WholeCluster(name)
		if err != nil {
			return nil, err
		}
		cluster, err := topology.ParseCluster(c.rel, c.Topology())
		if err != nil {
			return nil, err
		}
		t.Clusters = append(t.Clusters, cluster)
	}
	if t.VSwitches, err = p.wholeVSwitches(names["vswitches"]); err != nil {
		return nil, err
	}
	faults := topology.CheckAcross(hosts, t.Clusters, t.VSwitches)
	faults = append(faults, p.sharedAddresses(stated, addressed(t.Clusters, acted, writesPeers))...)
	faults = append(faults, p.repeatedOctets(t.Clusters, acted)...)
	faults = append(faults, p.refusedVMs(topology.CheckVMs(stated, t.Clusters, t.VSwitches, true), func(f *topology.VMFault) bool {
		return slices.ContainsFunc(f.Hosts, func(host string) bool { return slices.Contains(acted, host) })
	})...)
	return t, errors.Join(faults...)
}

// refusedVMs gives each of the faults that stops the command, and records the others as unused.
func (p *Project) refusedVMs(faults []*topology.VMFault, stops func(*topology.VMFault) bool) []error {
	var refused []error
	for _, fault := range faults {
		if stops(fault) {
			refused = append(refused, fault)
			continue
		}
		p.unused(fault.Path, fault)
	}
	return refused
}

// addressed is the hosts whose addresses the command uses.
func addressed(clusters []topology.Cluster, acted []string, writesPeers bool) []string {
	used := slices.Clone(acted)
	if !writesPeers {
		return used
	}
	for _, c := range clusters {
		for _, host := range acted {
			used = append(used, topology.APIPeers(c, host)...)
		}
	}
	return used
}

// sharedAddresses refuses each shared address that one of the hosts used has, and records the others as unused.
func (p *Project) sharedAddresses(hosts []topology.Host, used []string) []error {
	var refused []error
	for _, fault := range topology.CheckHostAddresses(hosts) {
		var shared *topology.SharedAddress
		if errors.As(fault, &shared) && !slices.Contains(used, shared.Host) && !slices.Contains(used, shared.Other) {
			p.unused(filepath.ToSlash(topology.HostFile("", shared.Host)), fault)
			continue
		}
		refused = append(refused, fmt.Errorf("%w in %s", fault, filepath.ToSlash(topology.HostFile("", shared.Other))))
	}
	return refused
}

// repeatedOctets refuses each repeated ip_last_octet of a cluster that lists one of the hosts acted, and records the others as unused.
func (p *Project) repeatedOctets(clusters []topology.Cluster, acted []string) []error {
	var refused []error
	for _, c := range clusters {
		path := filepath.ToSlash(topology.ClusterFile("", c.Name))
		used := slices.ContainsFunc(c.Hosts, func(host string) bool { return slices.Contains(acted, host) })
		for _, fault := range topology.CheckOctets(path, c) {
			if used {
				refused = append(refused, fault)
				continue
			}
			p.unused(path, fault)
		}
	}
	return refused
}

// Faults gives every fault in the settings and topology files at the paths rels, relative to the project, and every one between those
// that have none of their own.
func (p *Project) Faults(rels []string) []error {
	var faults []error
	var clusters []topology.Cluster
	var switches []topology.VSwitch
	var hosts []topology.Host
	switchesRead := true
	for _, rel := range rels {
		raw, err := os.ReadFile(filepath.Join(p.root, rel))
		if err == nil {
			_, err = topology.Validate(rel, raw)
		}
		if err == nil {
			switch filepath.ToSlash(filepath.Dir(rel)) {
			case "topology/hosts":
				var h topology.Host
				if h, err = topology.HostParts(rel, raw, vmHostFields...); err == nil {
					hosts = append(hosts, h)
				}
			case "topology/clusters":
				var c topology.Cluster
				if c, err = topology.ParseCluster(rel, raw); err == nil {
					clusters = append(clusters, c)
					faults = append(faults, topology.CheckOctets(rel, c)...)
				}
			case "topology/vswitches":
				var v topology.VSwitch
				if v, err = topology.ParseVSwitch(rel, raw); err == nil {
					switches = append(switches, v)
					err = topology.CheckVSwitchFile(rel, raw)
				}
			}
		}
		if err != nil {
			faults = append(faults, err)
			switchesRead = switchesRead && filepath.ToSlash(filepath.Dir(rel)) != "topology/vswitches"
		}
	}
	names, err := p.Hosts()
	if err != nil {
		return append(faults, err)
	}
	faults = append(faults, topology.CheckHostAddresses(hosts)...)
	faults = append(faults, topology.CheckAcross(names, clusters, switches)...)
	for _, fault := range topology.CheckVMs(hosts, clusters, switches, switchesRead) {
		faults = append(faults, fault)
	}
	return faults
}

// wholeVSwitches is what the vSwitch files of those names state, each judged against its schema.
func (p *Project) wholeVSwitches(names []string) ([]topology.VSwitch, error) {
	read := reads{}
	for _, name := range names {
		path := topology.VSwitchFile(p.root, name)
		raw, err := p.read.Text(path)
		if err != nil {
			return nil, err
		}
		read[path] = raw
		if _, err := topology.Validate(filepath.ToSlash(topology.VSwitchFile("", name)), raw); err != nil {
			return nil, topology.NameAlone(err)
		}
	}
	switches, err := topology.OtherVSwitches(read.file, p.root, "")
	if err != nil {
		return nil, err
	}
	p.warnOfVSwitches(read, switches)
	return switches, nil
}
