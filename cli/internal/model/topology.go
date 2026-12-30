// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"errors"
	"os"
	"path/filepath"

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

// Topology reads every topology file, and refuses a fault in one and one between them.
func (p *Project) Topology() (*Topology, error) {
	hosts, err := p.Hosts()
	if err != nil {
		return nil, err
	}
	t := &Topology{Hosts: map[string]map[string]any{}}
	for _, name := range hosts {
		h, err := p.Host(name)
		if err != nil {
			return nil, err
		}
		if t.Hosts[name], err = topology.Validate(h.rel, h.now); err != nil {
			return nil, err
		}
	}
	clusters, err := p.Clusters()
	if err != nil {
		return nil, err
	}
	for _, name := range clusters {
		c, err := p.WholeCluster(name)
		if err != nil {
			return nil, err
		}
		stated, err := topology.ParseCluster(c.rel, c.Topology())
		if err != nil {
			return nil, err
		}
		t.Clusters = append(t.Clusters, stated)
	}
	if t.VSwitches, err = p.wholeVSwitches(); err != nil {
		return nil, err
	}
	return t, errors.Join(topology.CheckAcross(hosts, t.Clusters, t.VSwitches)...)
}

// Faults gives every fault in the settings and topology files at the paths rels, relative to the project, and every one between those
// that have none of their own.
func (p *Project) Faults(rels []string) []error {
	var faults []error
	var clusters []topology.Cluster
	var switches []topology.VSwitch
	for _, rel := range rels {
		raw, err := os.ReadFile(filepath.Join(p.root, rel))
		if err == nil {
			_, err = topology.Validate(rel, raw)
		}
		if err == nil {
			switch filepath.ToSlash(filepath.Dir(rel)) {
			case "topology/clusters":
				var c topology.Cluster
				if c, err = topology.ParseCluster(rel, raw); err == nil {
					clusters = append(clusters, c)
				}
			case "topology/vswitches":
				var v topology.VSwitch
				if v, err = topology.ParseVSwitch(rel, raw); err == nil {
					switches = append(switches, v)
				}
			}
		}
		if err != nil {
			faults = append(faults, err)
		}
	}
	hosts, err := p.Hosts()
	if err != nil {
		return append(faults, err)
	}
	return append(faults, topology.CheckAcross(hosts, clusters, switches)...)
}

// wholeVSwitches is what every vSwitch file states, each judged against its schema.
func (p *Project) wholeVSwitches() ([]topology.VSwitch, error) {
	names, err := p.VSwitches()
	if err != nil {
		return nil, err
	}
	read := reads{}
	for _, name := range names {
		raw, err := read.file(topology.VSwitchFile(p.root, name))
		if err != nil {
			return nil, err
		}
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
