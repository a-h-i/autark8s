// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"fmt"
	"slices"
)

// Machines is what a plan does that can give a node the file's Kubernetes version, by node name, sorted.
type Machines struct {
	// Made are the nodes installed anew: added, or made again with a new system disk.
	Made []string
	// Changed are the other nodes whose machine config differs beyond the Kubernetes version.
	Changed []string
}

// Machines reads the plan's changes of system disks and machine configs; a plan that creates the cluster has none.
func (p Plan) Machines() Machines {
	var made, changed []string
	for _, c := range p.Changes {
		creates := slices.Contains(c.Actions, "create")
		switch {
		case c.Type == "talos_cluster" && c.Name == "this" && slices.Equal(c.Actions, []string{"create"}):
			return Machines{}
		case c.Type == "libvirt_volume" && (c.Name == "system" || c.Name == "system_controlplane") && creates:
			if node := nodeKey.FindStringSubmatch(c.Address); node != nil {
				made = append(made, node[1])
			}
		case c.Type == "talos_machine" && slices.Equal(c.Actions, []string{"create"}):
			made = append(made, fmt.Sprint(c.Index))
		case c.Type == "talos_machine" && (creates || c.ConfigUnknown && slices.Contains(c.Actions, "update")):
			changed = append(changed, fmt.Sprint(c.Index))
		}
	}
	slices.Sort(made)
	made = slices.Compact(made)
	slices.Sort(changed)
	return Machines{Made: made, Changed: slices.DeleteFunc(changed, func(n string) bool { return slices.Contains(made, n) })}
}
