// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremoval

import (
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tofu"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func TestTheRefusalOfALiveHostNamesThePageForEachKindOfVMOnIt(t *testing.T) {
	t.Parallel()
	const (
		start        = "atlas answers at 203.0.113.11 and has VMs: "
		why          = "\n`host remove` only forgets the VMs of a host that is off for good. To retire a working host, follow https://autark8s.org/docs/latest/runbooks/retire-a-host/, which wipes it. To take its VMs off it:"
		controlPlane = "\n  to move a control plane: https://autark8s.org/docs/latest/runbooks/move-a-control-plane/"
		worker       = "\n  to remove a worker: https://autark8s.org/docs/latest/procedures/remove-a-worker/ (check first, before any move: no steps take away a cluster's last worker or last data disk)"
		reused       = "\n  if atlas is off for good and another machine has its address: https://autark8s.org/docs/latest/runbooks/remove-a-host-that-is-gone-for-good/#2-take-it-out-of-the-project"
		unnamed      = "\n  ci/old: the state records it on atlas, no cluster file names it. Check where it is and what it is before anything else"
		elsewhere    = "\n  ci/cp-1: the state records it on atlas, its file puts it on borealis. Check where it runs before anything else; if on atlas, set its `host` back to atlas"
	)
	cp := topology.Node{Name: "cp-1", Host: "atlas", ControlPlane: true}
	w := topology.Node{Name: "worker-1", Host: "atlas"}
	moved := topology.Node{Name: "cp-1", Host: "borealis", ControlPlane: true}
	for name, c := range map[string]struct {
		nodes []topology.Node
		held  []string
		want  string
	}{
		"a control plane": {nodes: []topology.Node{cp}, want: start + "ci/cp-1" + why + controlPlane},
		"a worker":        {nodes: []topology.Node{w}, want: start + "ci/worker-1" + why + worker},
		"both":            {nodes: []topology.Node{cp, w}, want: start + "ci/cp-1, ci/worker-1" + why + controlPlane + worker},
		"a control plane the file puts elsewhere": {nodes: []topology.Node{moved}, held: []string{"cp-1"}, want: start + "ci/cp-1" + why + elsewhere + reused + controlPlane},
		"a VM no file names":                      {held: []string{"old"}, want: start + "ci/old" + why + unnamed + reused},
		"a worker and a VM no file names":         {nodes: []topology.Node{w}, held: []string{"old"}, want: start + "ci/worker-1, ci/old" + why + unnamed + reused + worker},
	} {
		seen := Seen{Host: "atlas", Address: "203.0.113.11", Answers: true, Clusters: []Cluster{{Name: "ci",
			Topology: topology.Cluster{Nodes: c.nodes}, State: tofu.HostState{VMs: c.held}}}}
		if _, err := seen.Undecided(nil); err == nil || err.Error() != c.want {
			t.Errorf("%s: got %v\nwant %s", name, err, c.want)
		}
	}
}

func TestTheRefusalToEmptyAClusterSuggestsMovingAControlPlane(t *testing.T) {
	t.Parallel()
	nodes := []topology.Node{{Name: "agent-1", Host: "atlas"}, {Name: "cp-1", Host: "atlas", ControlPlane: true}}
	err := Cluster{Name: "ci", Topology: topology.Cluster{Hosts: []string{"atlas"}, Nodes: nodes}}.leftEmpty("atlas")
	const want = "as with --move ci/cp-1=<host>; "
	if !strings.Contains(err.Error(), want) {
		t.Errorf("got %v, want %s", err, want)
	}
}
