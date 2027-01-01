// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"fmt"
	"path/filepath"
	"slices"
)

// CheckAcross gives every fault between the topology files of a project, where each file has none of its own: a cluster that lists a
// host without a file, has a VM on a host it does not list, has another's ID or is on two vSwitches, and a VLAN of two vSwitches.
func CheckAcross(hosts []string, clusters []Cluster, switches []VSwitch) []error {
	var faults []error
	add := func(err error) {
		if err != nil {
			faults = append(faults, err)
		}
	}
	for _, c := range clusters {
		path := filepath.ToSlash(ClusterFile("", c.Name))
		for _, host := range c.Hosts {
			if !slices.Contains(hosts, host) {
				add(fmt.Errorf("%s: %w", path, NoHostFile(host)))
			}
		}
		add(CheckPlaced(path, c))
		add(CheckOwnID(path, c, clusters))
		if err := checkOneVSwitch(switches, c.Name); err != nil {
			add(fmt.Errorf("%s: %w", path, err))
		}
	}
	for i, v := range switches {
		if err := CheckConflicts(switches[:i], 0, v.VLAN, nil); err != nil {
			add(fmt.Errorf("%s: %w", filepath.ToSlash(VSwitchFile("", v.Name)), err))
		}
	}
	return faults
}

// CheckOctets gives a fault for each VM of the cluster that has the ip_last_octet of one before it.
func CheckOctets(path string, c Cluster) []error {
	var faults []error
	first := map[int]string{}
	for _, n := range c.Nodes {
		if other, taken := first[n.IPLastOctet]; taken {
			faults = append(faults, fmt.Errorf("%s: VMs %s and %s both have ip_last_octet %d", path, other, n.Name, n.IPLastOctet))
			continue
		}
		first[n.IPLastOctet] = n.Name
	}
	return faults
}

// SharedAddress is the fault of a host that has the address of the host Other.
type SharedAddress struct{ Host, Other, Address string }

func (s *SharedAddress) Error() string {
	path := filepath.ToSlash(HostFile("", s.Host))
	return fmt.Sprintf("%s: address %s is also that of the host %s", path, s.Address, s.Other)
}

// CheckHostAddresses gives a *SharedAddress for each host that has the address of one before it.
func CheckHostAddresses(hosts []Host) []error {
	var faults []error
	first := map[string]string{}
	for _, h := range hosts {
		if other, taken := first[h.Address]; taken {
			faults = append(faults, &SharedAddress{Host: h.Name, Other: other, Address: h.Address})
			continue
		}
		first[h.Address] = h.Name
	}
	return faults
}
