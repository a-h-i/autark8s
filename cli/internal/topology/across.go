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
