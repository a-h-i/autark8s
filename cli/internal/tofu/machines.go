// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"fmt"
	"slices"
)

// Machines is what a plan does to the nodes' machine configs, by node name.
type Machines struct {
	// NewCluster is whether the plan creates the cluster's bootstrap and replaces none.
	NewCluster bool
	// Touched is whether the plan creates or updates a talos_machine.
	Touched bool
	// Created are the nodes the plan only creates.
	Created []string
	// Changed are the nodes it creates, replaces, or gives a machine config that differs beyond the Kubernetes version; sorted.
	Changed []string
}

// Machines reads the plan's talos_machine and talos_cluster changes.
func (p Plan) Machines() Machines {
	var m Machines
	for _, c := range p.Changes {
		creates := slices.Contains(c.Actions, "create")
		switch {
		case c.Type == "talos_cluster" && c.Name == "this":
			m.NewCluster = creates && !slices.Contains(c.Actions, "delete")
		case c.Type == "talos_machine" && (creates || slices.Contains(c.Actions, "update")):
			node := fmt.Sprint(c.Index)
			m.Touched = true
			if slices.Equal(c.Actions, []string{"create"}) {
				m.Created = append(m.Created, node)
			}
			if creates || c.ConfigUnknown {
				m.Changed = append(m.Changed, node)
			}
		}
	}
	slices.Sort(m.Changed)
	return m
}
