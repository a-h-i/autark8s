// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"fmt"
	"slices"
)

// Machines is what a plan does to the cluster's nodes that bears on their Kubernetes version, by node name, sorted.
type Machines struct {
	// NewCluster is whether the plan creates the cluster, which then has no node.
	NewCluster bool
	// Made are the nodes installed anew: added, or made again with a new system disk.
	Made []string
	// Added are the made nodes the cluster did not have.
	Added []string
	// Changed are the other nodes whose machine config differs beyond the Kubernetes version.
	Changed []string
	// Lost are the nodes the cluster had whose VM is gone, with its disk or without, and that the plan makes or starts again.
	Lost []string
}

// Machines reads the plan's changes of VMs, system disks and machine configs.
func (p Plan) Machines() Machines {
	var made, changed, added, lost []string
	for _, c := range p.Changes {
		creates := slices.Contains(c.Actions, "create")
		switch {
		case c.Type == "talos_cluster" && c.Name == "this" && slices.Equal(c.Actions, []string{"create"}):
			return Machines{NewCluster: true}
		case c.Type == "libvirt_volume" && (c.Name == "system" || c.Name == "system_controlplane") && creates:
			if node := nodeKey.FindStringSubmatch(c.Address); node != nil {
				made = append(made, node[1])
				if slices.Equal(c.Actions, []string{"create"}) {
					lost = append(lost, node[1])
				}
			}
		case c.Type == "libvirt_domain" && c.Name == "this" && slices.Equal(c.Actions, []string{"create"}):
			if node := nodeKey.FindStringSubmatch(c.Address); node != nil {
				lost = append(lost, node[1])
			}
		case c.Type == "talos_machine" && slices.Equal(c.Actions, []string{"create"}):
			made = append(made, fmt.Sprint(c.Index))
			added = append(added, fmt.Sprint(c.Index))
		case c.Type == "talos_machine" && (creates || c.ConfigUnknown && slices.Contains(c.Actions, "update")):
			changed = append(changed, fmt.Sprint(c.Index))
		}
	}
	for _, names := range []*[]string{&made, &added, &changed, &lost} {
		slices.Sort(*names)
		*names = slices.Compact(*names)
	}
	return Machines{
		Made:    made,
		Added:   added,
		Changed: slices.DeleteFunc(changed, func(n string) bool { return slices.Contains(made, n) }),
		Lost:    slices.DeleteFunc(lost, func(n string) bool { return slices.Contains(added, n) }),
	}
}
