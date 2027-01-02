// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package upgrade

import (
	"errors"
	"slices"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/clusterhealth"
)

func TestAStateIsSaidAndJudged(t *testing.T) {
	failed := errors.New("talosctl failed")
	healthy := ControlPlane{Name: "cp-1", Address: "10.0.0.1", Etcd: clusterhealth.Etcd{Healthy: true}}
	for name, c := range map[string]struct {
		state State
		lines []string
		fault bool
	}{
		"nothing to say": {State{Cluster: "small", ControlPlanes: []ControlPlane{healthy}, Nodes: []ListedNode{{Name: "cp-1", Ready: true}}}, nil, false},
		"failed reads are no fault": {
			State{Cluster: "small", ControlPlanes: []ControlPlane{{Name: "cp-1", Address: "10.0.0.1", Etcd: clusterhealth.Etcd{Err: failed}}}, NodesErr: errors.New("kubectl failed")},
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

func TestAStateIsComparedWithTheWantedVersion(t *testing.T) {
	nodes := func(kubelet string) []ListedNode {
		return []ListedNode{{Name: "cp-1", Ready: true, Kubelet: "v1.37.4"}, {Name: "w-1", Ready: true, Kubelet: kubelet}}
	}
	confirmed := "all 2 nodes of small are Ready on Kubernetes v1.37.4"
	for name, c := range map[string]struct {
		nodes        []ListedNode
		wanted       string
		lines        []string
		behind       bool
		confirmation string
	}{
		"every node on it":                             {nodes("v1.37.4"), "v1.37.4", nil, false, confirmed},
		"a wanted version without v":                   {nodes("v1.37.4"), "1.37.4", nil, false, confirmed},
		"a kubelet behind":                             {nodes("v1.37.3"), "v1.37.4", []string{"w-1 runs Kubernetes v1.37.3"}, true, ""},
		"a kubelet that reports no version is neither": {nodes(""), "v1.37.4", nil, false, ""},
		"nothing wanted compares nothing":              {nodes("v1.37.3"), "", nil, false, ""},
		"no node listed":                               {nil, "v1.37.4", nil, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			state := State{Cluster: "small", Nodes: c.nodes, Wanted: c.wanted}
			if got := state.Lines(); !slices.Equal(got, c.lines) {
				t.Errorf("got %q, want %q", got, c.lines)
			}
			if got := state.Behind(); got != c.behind {
				t.Errorf("behind is %v", got)
			}
			if got := state.Confirmation(); got != c.confirmation {
				t.Errorf("got %q, want %q", got, c.confirmation)
			}
		})
	}
}
