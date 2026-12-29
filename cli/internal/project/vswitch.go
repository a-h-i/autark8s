// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"bytes"
	_ "embed"
	"fmt"
	"slices"
	"text/template"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

//go:embed vswitch.yaml.tmpl
var vswitchStarter string

var vswitchTemplate = template.Must(template.New("vswitch").Parse(vswitchStarter))

// The VLAN IDs the vSwitch schema allows.
const (
	minVLAN = 4000
	maxVLAN = 4091
)

// ValidVLAN says whether a vSwitch may have the VLAN ID.
func ValidVLAN(vlan int) bool { return vlan >= minVLAN && vlan <= maxVLAN }

// VSwitch is what a vSwitch's starter topology file is written from.
type VSwitch struct {
	ID       int
	Subnets  []Subnet
	Name     string
	VLAN     int // 0 takes the lowest VLAN no vSwitch has.
	Clusters []string
}

func (v VSwitch) validate() error {
	if err := checkName(v.Name); err != nil {
		return err
	}
	switch {
	case v.VLAN != 0 && !ValidVLAN(v.VLAN):
		return fmt.Errorf("vlan %d: must be %d to %d", v.VLAN, minVLAN, maxVLAN)
	}
	return checkNewClusters(v.Clusters)
}

// checkNewClusters refuses, name by name, one that is no cluster's or is named twice.
func checkNewClusters(clusters []string) error {
	for i, c := range clusters {
		if err := checkClusterName(c); err != nil {
			return err
		}
		if slices.Contains(clusters[:i], c) {
			return fmt.Errorf("cluster %s is named twice", c)
		}
	}
	return nil
}

func checkClusterName(cluster string) error {
	if checkName(cluster) != nil {
		return fmt.Errorf("cluster %q is not a cluster's name", cluster)
	}
	return nil
}

// checkClustersExist refuses the first cluster the project has no file for.
func checkClustersExist(root string, clusters []string) error {
	for _, c := range clusters {
		if _, err := topology.ReadCluster(root, c); err != nil {
			return err
		}
	}
	return nil
}

// checkNotOn refuses the first of the clusters that other, one of the switches, lists.
func checkNotOn(other topology.VSwitch, switches []topology.VSwitch, clusters []string) error {
	for _, c := range clusters {
		if slices.Contains(topology.SwitchesListing(switches, c), other.Name) {
			return fmt.Errorf("cluster %s is on vSwitch %s already", c, other.Name)
		}
	}
	return nil
}

// AddVSwitch writes the vSwitch's starter topology file into the project at root: its VLAN and the
// clusters on it, with no public addresses. It never overwrites a file.
func AddVSwitch(root string, v VSwitch) (string, error) {
	if err := v.validate(); err != nil {
		return "", err
	}
	if err := checkClustersExist(root, v.Clusters); err != nil {
		return "", err
	}
	others, err := topology.VSwitches(root)
	if err != nil {
		return "", err
	}
	vlans := map[int]string{}
	for _, other := range others {
		if v.ID != 0 && other.Name == v.Name {
			return "", fmt.Errorf("%s already exists", v.Name)
		}
		if v.ID != 0 && other.ProviderID == v.ID {
			return "", fmt.Errorf("provider_id %d already belongs to %s", v.ID, other.Name)
		}
		vlans[other.VLAN] = other.Name
		if err := checkNotOn(other, others, v.Clusters); err != nil {
			return "", err
		}
	}
	if v.VLAN == 0 {
		for vlan := minVLAN; vlan <= maxVLAN && v.VLAN == 0; vlan++ {
			if _, taken := vlans[vlan]; !taken {
				v.VLAN = vlan
			}
		}
		if v.VLAN == 0 {
			return "", fmt.Errorf("every VLAN from %d to %d is taken", minVLAN, maxVLAN)
		}
	} else if other, taken := vlans[v.VLAN]; taken {
		return "", fmt.Errorf("vlan %d is vSwitch %s's", v.VLAN, other)
	}
	var out bytes.Buffer
	if err := vswitchTemplate.Execute(&out, v); err != nil {
		return "", err
	}
	path := topology.VSwitchFile(root, v.Name)
	return path, writeNew(path, out.Bytes())
}
