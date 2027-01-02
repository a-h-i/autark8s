// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"slices"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

func TestOnlyAClusterOfSeveralHostsIsToldOfTheVSwitchBeforeTheSync(t *testing.T) {
	commands := func(hosts ...string) (vswitch, sync int) {
		c := Cluster{Spec: project.NewCluster{Topology: project.Cluster{Name: "ci", Hosts: hosts}}}
		next := c.Next(model.ClusterAdded{})
		at := func(command string) int {
			return slices.IndexFunc(next, func(i output.Instruction) bool { return i.Command == command })
		}
		return at("autark8s vswitch add <vswitch> --cluster ci"), at("autark8s cluster sync ci --files-only")
	}
	if vswitch, _ := commands("host-1"); vswitch >= 0 {
		t.Error("a cluster of one host is told to use a vSwitch")
	}
	if vswitch, sync := commands("host-1", "host-2"); vswitch < 0 || vswitch > sync {
		t.Errorf("two hosts: the vSwitch is step %d, the sync %d", vswitch, sync)
	}
}
