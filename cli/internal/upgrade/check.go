// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package upgrade

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/clusterhealth"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// State is what a check of etcd and the nodes read.
type State struct {
	Cluster string
	// ControlPlanes are in the order of the cluster's file.
	ControlPlanes []ControlPlane
	// Nodes are those Kubernetes lists, in the order of the cluster's file, those it does not have last.
	Nodes []ListedNode
	// NodesErr is why the nodes could not be listed.
	NodesErr error
	// Wanted is the version every kubelet should be on; empty, the versions are not compared.
	Wanted string
}

// ControlPlane is a control plane of the cluster's file and its etcd.
type ControlPlane struct {
	Name, Address string
	Etcd          clusterhealth.Etcd
}

// ListedNode is a node Kubernetes lists, named and addressed as the cluster's file does, or else as Kubernetes does.
type ListedNode struct {
	Name, Address string
	Ready         bool
	Kubelet       string
	// Unfiled is a node the cluster's file does not have.
	Unfiled bool
}

// Check reads whether etcd is healthy on every control plane and every node is Ready, all at once. The state is empty when
// ctx is cancelled.
func (r Run) Check(ctx context.Context, cluster topology.Cluster, dir string) State {
	var controlPlanes []ControlPlane
	var addresses []string
	for _, n := range cluster.Nodes {
		if n.ControlPlane {
			address := cluster.Address(n)
			controlPlanes = append(controlPlanes, ControlPlane{Name: n.Name, Address: address})
			addresses = append(addresses, address)
		}
	}
	var nodes []KubeNode
	var err error
	listed := make(chan struct{})
	go func() {
		defer close(listed)
		nodes, err = Nodes(ctx, r.Env, cluster, dir)
	}()
	etcd := clusterhealth.EtcdHealth(ctx, r.Env, r.Talosconfig, addresses)
	<-listed
	if ctx.Err() != nil {
		return State{}
	}
	for i, answer := range etcd {
		controlPlanes[i].Etcd = answer
	}
	return State{Cluster: cluster.Name, ControlPlanes: controlPlanes, Nodes: inFileOrder(cluster, nodes), NodesErr: err}
}

// inFileOrder names the listed nodes and sorts them as the cluster's file lists them, those it does not have last.
func inFileOrder(cluster topology.Cluster, listed []KubeNode) []ListedNode {
	// inFile is the index of the node in the cluster's file, matched by address, or -1.
	inFile := func(n KubeNode) int {
		return slices.IndexFunc(cluster.Nodes, func(f topology.Node) bool { return slices.Contains(n.Addresses, cluster.Address(f)) })
	}
	place := func(n KubeNode) int {
		if i := inFile(n); i >= 0 {
			return i
		}
		return len(cluster.Nodes)
	}
	slices.SortStableFunc(listed, func(a, b KubeNode) int { return place(a) - place(b) })
	var nodes []ListedNode
	for _, n := range listed {
		node := ListedNode{Name: n.Name, Ready: n.Ready, Kubelet: n.Kubelet}
		if i := inFile(n); i >= 0 {
			node.Name, node.Address = cluster.Nodes[i].Name, cluster.Address(cluster.Nodes[i])
		} else if len(n.Addresses) > 0 {
			node.Address = n.Addresses[0]
		}
		node.Unfiled = !slices.ContainsFunc(cluster.Nodes, func(f topology.Node) bool { return f.Name == node.Name })
		nodes = append(nodes, node)
	}
	return nodes
}

// Fault says whether the check found an etcd that is not healthy or a node that is not Ready; a failed read is none.
func (s State) Fault() bool {
	unhealthy := slices.ContainsFunc(s.ControlPlanes, func(c ControlPlane) bool { return c.Etcd.Err == nil && !c.Etcd.Healthy })
	notReady := slices.ContainsFunc(s.Nodes, func(n ListedNode) bool { return !n.Ready })
	return unhealthy || notReady
}

// Behind says whether a node's kubelet reports another version than the wanted one; a node that reports none does not.
func (s State) Behind() bool {
	return slices.ContainsFunc(s.Nodes, s.behind)
}

func (s State) behind(n ListedNode) bool {
	return s.Wanted != "" && n.Kubelet != "" && WithV(n.Kubelet) != WithV(s.Wanted)
}

// Confirmation says that every listed node is Ready on the wanted version, or is empty where that is not so.
func (s State) Confirmation() string {
	other := func(n ListedNode) bool { return !n.Ready || n.Kubelet == "" || s.behind(n) }
	if s.Wanted == "" || len(s.Nodes) == 0 || slices.ContainsFunc(s.Nodes, other) {
		return ""
	}
	return fmt.Sprintf("all %d nodes of %s are Ready on Kubernetes %s", len(s.Nodes), s.Cluster, WithV(s.Wanted))
}

// WithV is the version with its leading v.
func WithV(version string) string { return "v" + strings.TrimPrefix(version, "v") }

// Lines are the state as text: a line for each fault, each kubelet behind and each read that failed.
func (s State) Lines() []string {
	var lines []string
	for _, c := range s.ControlPlanes {
		name := Named(c.Name, c.Address)
		switch {
		case c.Etcd.Err != nil:
			lines = append(lines, fmt.Sprintf("could not read whether etcd is healthy on %s: %v", name, c.Etcd.Err))
		case !c.Etcd.Healthy:
			lines = append(lines, "etcd is not healthy on "+name)
		}
	}
	if s.NodesErr != nil {
		lines = append(lines, fmt.Sprintf("could not read whether the nodes of %s are Ready: %v", s.Cluster, s.NodesErr))
	}
	for _, n := range s.Nodes {
		if !n.Ready {
			lines = append(lines, Named(n.Name, n.Address)+" is not Ready")
		}
		if s.behind(n) {
			lines = append(lines, Named(n.Name, n.Address)+" runs Kubernetes "+n.Kubelet)
		}
	}
	return lines
}

// Gone says where the way on is if a node that is not Ready is on a host gone for good, or "" where the cluster's file has
// no such node; docs is the website's documentation.
func (s State) Gone(docs string) string {
	if !slices.ContainsFunc(s.Nodes, func(n ListedNode) bool { return !n.Ready && !n.Unfiled }) {
		return ""
	}
	return "if the host of a node that is not Ready is gone for good, never to come back, the way on is " + docs + "/runbooks/remove-a-host-that-is-gone-for-good/"
}

// Named is a node's name with its address, or the name alone where it has none.
func Named(name, address string) string {
	if address == "" {
		return name
	}
	return name + " (" + address + ")"
}
