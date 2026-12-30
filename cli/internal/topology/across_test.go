// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"errors"
	"testing"
)

func TestCheckAcrossGivesEveryFaultBetweenTheFiles(t *testing.T) {
	blue := Cluster{Name: "blue", ID: 1, Hosts: []string{"a"}, Nodes: []Node{{Name: "cp", Host: "a"}}}
	green := Cluster{Name: "green", ID: 2, Hosts: []string{"a"}}
	one := VSwitch{Name: "one", VLAN: 4000, Clusters: map[string]bool{"blue": true}}
	two := VSwitch{Name: "two", VLAN: 4001}
	for name, c := range map[string]struct {
		change func(blue, green *Cluster, one, two *VSwitch)
		want   string
	}{
		"no fault":       {func(_, _ *Cluster, _, _ *VSwitch) {}, ""},
		"no vlan at all": {func(_, _ *Cluster, one, two *VSwitch) { one.VLAN, two.VLAN = 0, 0 }, ""},
		"a host without a file": {
			func(blue, _ *Cluster, _, _ *VSwitch) { blue.Hosts = []string{"a", "gone"} },
			"topology/clusters/blue.yaml: " + NoHostFile("gone").Error(),
		},
		"a VM on a host that is not listed": {
			func(_, green *Cluster, _, _ *VSwitch) { green.Nodes = []Node{{Name: "w", Host: "b"}} },
			"topology/clusters/green.yaml: a VM is on a host that hosts does not list: w on b",
		},
		"an ID used twice, and a VLAN": {
			func(_, green *Cluster, _, two *VSwitch) { green.ID, two.VLAN = 1, 4000 },
			"topology/clusters/blue.yaml: id 1 is also that of the cluster green\n" +
				"topology/clusters/green.yaml: id 1 is also that of the cluster blue\n" +
				"topology/vswitches/two.yaml: VLAN 4000 already belongs to one",
		},
		"a cluster on two vSwitches": {
			func(_, _ *Cluster, _, two *VSwitch) { two.Clusters = map[string]bool{"blue": true} },
			"topology/clusters/blue.yaml: cluster blue is in more than one vSwitch file: one, two",
		},
	} {
		blue, green, one, two := blue, green, one, two
		c.change(&blue, &green, &one, &two)
		got := ""
		if err := errors.Join(CheckAcross([]string{"a", "b"}, []Cluster{blue, green}, []VSwitch{one, two})...); err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%s: got\n%s\nwant\n%s", name, got, c.want)
		}
	}
}
