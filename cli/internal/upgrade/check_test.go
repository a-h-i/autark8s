// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package upgrade

import (
	"errors"
	"slices"
	"testing"
)

func TestAStateIsSaidAndJudged(t *testing.T) {
	failed := errors.New("talosctl failed")
	healthy := ControlPlane{Name: "cp-1", Address: "10.0.0.1", Etcd: Etcd{Healthy: true}}
	for name, c := range map[string]struct {
		state State
		lines []string
		fault bool
	}{
		"nothing to say": {State{Cluster: "small", ControlPlanes: []ControlPlane{healthy}, Nodes: []ListedNode{{Name: "cp-1", Ready: true}}}, nil, false},
		"failed reads are no fault": {
			State{Cluster: "small", ControlPlanes: []ControlPlane{{Name: "cp-1", Address: "10.0.0.1", Etcd: Etcd{Err: failed}}}, NodesErr: errors.New("kubectl failed")},
			[]string{
				"could not read whether etcd is healthy on cp-1 (10.0.0.1): talosctl failed",
				"could not read whether the nodes of small are Ready: kubectl failed",
			},
			false,
		},
		"an unhealthy etcd": {
			State{ControlPlanes: []ControlPlane{{Name: "cp-1", Address: "10.0.0.1"}}},
			[]string{"etcd is not healthy on cp-1 (10.0.0.1)"},
			true,
		},
		"a node with no address that is not Ready": {
			State{ControlPlanes: []ControlPlane{healthy}, Nodes: []ListedNode{{Name: "joined-by-hand"}}},
			[]string{"joined-by-hand is not Ready"},
			true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := c.state.Lines(); !slices.Equal(got, c.lines) {
				t.Errorf("got %q, want %q", got, c.lines)
			}
			if got := c.state.Fault(); got != c.fault {
				t.Errorf("fault is %v", got)
			}
		})
	}
}
