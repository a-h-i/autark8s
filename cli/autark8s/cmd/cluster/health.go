// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"context"
	"fmt"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/upgrade"
)

// health is what the check of etcd and the nodes has to say: a line for each finding, and whether any of them is a fault.
type health struct {
	lines []string
	fault bool
}

// check reads whether etcd is healthy on every control plane and every node is Ready, all at once. It finds nothing when
// ctx is cancelled.
func (u upgrading) check(ctx context.Context) health {
	var controlPlanes []topology.Node
	var addresses []string
	for _, n := range u.cluster.Nodes {
		if n.ControlPlane {
			controlPlanes = append(controlPlanes, n)
			addresses = append(addresses, u.cluster.Address(n))
		}
	}
	var nodes []upgrade.KubeNode
	var err error
	listed := make(chan struct{})
	go func() {
		defer close(listed)
		nodes, err = upgrade.Nodes(ctx, u.run.Env, u.cluster.Name, u.dir)
	}()
	etcd := upgrade.EtcdHealth(ctx, u.run.Env, u.run.Talosconfig, addresses)
	<-listed
	if ctx.Err() != nil {
		return health{}
	}

	var found health
	for i, a := range etcd {
		name := u.node(u.cluster.Address(controlPlanes[i]))
		switch {
		case a.Err != nil:
			found.lines = append(found.lines, fmt.Sprintf("could not read whether etcd is healthy on %s: %v", name, a.Err))
		case !a.Healthy:
			found.faulty("etcd is not healthy on " + name)
		}
	}
	if err != nil {
		found.lines = append(found.lines, fmt.Sprintf("could not read whether the nodes of %s are Ready: %v", u.cluster.Name, err))
	}
	for _, n := range u.inFileOrder(nodes) {
		if !n.Ready {
			found.faulty(u.kubeName(n) + " is not Ready")
		}
	}
	return found
}

func (h *health) faulty(line string) {
	h.lines, h.fault = append(h.lines, line), true
}

// inFileOrder sorts the nodes as the cluster's file lists them, those it does not have last.
func (u upgrading) inFileOrder(nodes []upgrade.KubeNode) []upgrade.KubeNode {
	place := func(n upgrade.KubeNode) int {
		if i := u.inFile(n); i >= 0 {
			return i
		}
		return len(u.cluster.Nodes)
	}
	slices.SortStableFunc(nodes, func(a, b upgrade.KubeNode) int { return place(a) - place(b) })
	return nodes
}

// inFile is the index of the node in the cluster's file, matched by address, or -1.
func (u upgrading) inFile(n upgrade.KubeNode) int {
	return slices.IndexFunc(u.cluster.Nodes, func(f topology.Node) bool { return slices.Contains(n.Addresses, u.cluster.Address(f)) })
}

// kubeName names a node as the cluster's file does, or else as Kubernetes does.
func (u upgrading) kubeName(n upgrade.KubeNode) string {
	switch i := u.inFile(n); {
	case i >= 0:
		return u.node(u.cluster.Address(u.cluster.Nodes[i]))
	case len(n.Addresses) > 0:
		return n.Name + " (" + n.Addresses[0] + ")"
	}
	return n.Name
}
