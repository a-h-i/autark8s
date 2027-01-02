// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package hostremoval takes a host that is gone out of a project: out of its clusters' files and OpenTofu states, and its own files.
package hostremoval

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Runbook is the published page for a host that is gone for good.
const Runbook = "https://autark8s.org/docs/latest/runbooks/remove-a-host-that-is-gone-for-good/"

const (
	addServerFirst   = Runbook + "#if-the-other-hosts-have-no-room"
	moveControlPlane = "https://autark8s.org/docs/latest/runbooks/move-a-control-plane/"
	removeWorker     = "https://autark8s.org/docs/latest/procedures/remove-a-worker/"
	retireHost       = "https://autark8s.org/docs/latest/runbooks/retire-a-host/"
	reusedAddress    = Runbook + "#2-take-it-out-of-the-project"
)

// VM is a cluster's VM: two clusters can have one of the same name.
type VM struct{ Cluster, Name string }

func (v VM) String() string { return v.Cluster + "/" + v.Name }

// Choice is where a VM of the host goes; an empty To drops it.
type Choice struct {
	VM
	To string
}

// ParseMove reads <cluster>/<vm>=<host>.
func ParseMove(text string) (Choice, error) {
	name, to, ok := strings.Cut(text, "=")
	vm, err := parseVM(name)
	if !ok || to == "" || err != nil {
		return Choice{}, fmt.Errorf("--move %s: write it as <cluster>/<vm>=<host>", text)
	}
	return Choice{vm, to}, nil
}

// ParseDestroy reads <cluster>/<vm>.
func ParseDestroy(text string) (Choice, error) {
	vm, err := parseVM(text)
	if err != nil {
		return Choice{}, fmt.Errorf("--destroy %s: write it as <cluster>/<vm>", text)
	}
	return Choice{VM: vm}, nil
}

func parseVM(text string) (VM, error) {
	cluster, name, _ := strings.Cut(text, "/")
	if cluster == "" || name == "" || strings.ContainsAny(name, "/=") {
		return VM{}, errors.New("not a VM's name")
	}
	return VM{cluster, name}, nil
}

// Seen is what was observed of the project and the host.
type Seen struct {
	Host    string
	Address string
	// Answers is whether something answers at the host's address.
	Answers bool
	// Hosts are the project's, the one to remove included.
	Hosts    []string
	Clusters []Cluster
	// Project is where a destination's file is looked up.
	Project *model.Project

	host *model.Host
	// secrets says the host has a secrets file.
	secrets bool
}

// lookUp refuses a destination with a wrong name, or with a fault in what gives its room. One the project has no file for passes.
func (s Seen) lookUp(host string) error {
	if err := topology.CheckName(topology.HostKind, host); err != nil {
		return err
	}
	if !slices.Contains(s.Hosts, host) {
		return nil
	}
	held, err := s.Project.Host(host)
	if err != nil {
		return err
	}
	_, err = held.Read("hardware", "storage", "cpus", "reserve_mib")
	return err
}

// Cluster is one cluster of the project.
type Cluster struct {
	Name     string
	Topology topology.Cluster
	// State is what its state holds on the host.
	State tofu.HostState

	held *model.Cluster
	root tofu.Root
}

// names is whether the cluster's file names the host.
func (c Cluster) names(host string) bool {
	return slices.Contains(c.Topology.Hosts, host) || len(c.on(host)) > 0
}

func (c Cluster) on(host string) []topology.Node {
	var nodes []topology.Node
	for _, n := range c.Topology.Nodes {
		if n.Host == host {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

func (c Cluster) node(name string) (topology.Node, bool) {
	i := slices.IndexFunc(c.Topology.Nodes, func(n topology.Node) bool { return n.Name == name })
	if i < 0 {
		return topology.Node{}, false
	}
	return c.Topology.Nodes[i], true
}

// VMs are the VMs on the host, in a cluster's file or only in its state.
func (s Seen) VMs() []VM {
	var vms []VM
	for _, c := range s.Clusters {
		for _, n := range c.on(s.Host) {
			vms = append(vms, VM{c.Name, n.Name})
		}
		for _, name := range c.State.VMs {
			if vm := (VM{c.Name, name}); !slices.Contains(vms, vm) {
				vms = append(vms, vm)
			}
		}
	}
	return vms
}

// Undecided lists the VMs the clusters' files have on the host that no choice names, and refuses a host that can't be removed or a choice that can't be made.
func (s Seen) Undecided(choices []Choice) ([]VM, error) {
	if vms := s.VMs(); s.Answers && len(vms) > 0 {
		return nil, fmt.Errorf("%s answers at %s and has VMs: %s\n`host remove` only forgets the VMs of a host that is off for good. To retire a working host, follow %s, which wipes it. To take its VMs off it:%s",
			s.Host, s.Address, join(vms), retireHost, s.waysOff(vms))
	}
	chosen := map[VM]Choice{}
	for _, c := range choices {
		if _, twice := chosen[c.VM]; twice {
			return nil, fmt.Errorf("%s is named twice in --move and --destroy", c.VM)
		}
		if err := s.check(c); err != nil {
			return nil, err
		}
		chosen[c.VM] = c
	}
	if err := s.refuseSameName(chosen); err != nil {
		return nil, err
	}
	var left []VM
	for _, c := range s.Clusters {
		for _, n := range c.on(s.Host) {
			if _, ok := chosen[VM{c.Name, n.Name}]; !ok {
				left = append(left, VM{c.Name, n.Name})
			}
		}
	}
	return left, nil
}

// waysOff says what to check of the VMs the files don't place here, then names the page for each kind the files do give.
func (s Seen) waysOff(vms []VM) string {
	var doubts string
	var controlPlane, worker bool
	for _, vm := range vms {
		i := slices.IndexFunc(s.Clusters, func(c Cluster) bool { return c.Name == vm.Cluster })
		node, known := s.Clusters[i].node(vm.Name)
		if !known {
			doubts += fmt.Sprintf("\n  %s: the state records it on %s, no cluster file names it. Check where it is and what it is before anything else", vm, s.Host)
			continue
		}
		if node.Host != s.Host {
			doubts += fmt.Sprintf("\n  %s: the state records it on %s, its file puts it on %s. Check where it runs before anything else; if on %s, set its `host` back to %s",
				vm, s.Host, node.Host, s.Host, s.Host)
		}
		controlPlane = controlPlane || node.ControlPlane
		worker = worker || !node.ControlPlane
	}
	ways := doubts
	if doubts != "" {
		ways += fmt.Sprintf("\n  if %s is off for good and another machine has its address: %s", s.Host, reusedAddress)
	}
	if controlPlane {
		ways += "\n  to move a control plane: " + moveControlPlane
	}
	if worker {
		ways += "\n  to remove a worker: " + removeWorker + " (check first, before any move: no steps take away a cluster's last worker or last data disk)"
	}
	return ways
}

// check refuses a choice for a VM that isn't on the host, unless an earlier run made it, and a move to a host that can't take one.
func (s Seen) check(c Choice) error {
	i := slices.IndexFunc(s.Clusters, func(have Cluster) bool { return have.Name == c.Cluster })
	if i < 0 {
		return fmt.Errorf("%s: the project has no cluster %s", c.VM, c.Cluster)
	}
	node, found := s.Clusters[i].node(c.Name)
	if c.To != "" && c.To != s.Host {
		if err := s.lookUp(c.To); err != nil {
			return err
		}
	}
	switch {
	case c.To == s.Host:
		return fmt.Errorf("%s can't move to %s: that is the host being removed", c.VM, c.To)
	case c.To != "" && !slices.Contains(s.Hosts, c.To):
		return fmt.Errorf("%s can't move to %s: the project has no such host", c.VM, c.To)
	case !found && c.To != "":
		return fmt.Errorf("%s: the cluster %s has no VM %s", c.VM, c.Cluster, c.Name)
	case found && node.Host != s.Host && node.Host != c.To:
		return fmt.Errorf("%s is on %s, not on %s", c.VM, node.Host, s.Host)
	}
	return nil
}

// refuseSameName refuses a move to a host that has, or is given, another VM of the same name.
func (s Seen) refuseSameName(chosen map[VM]Choice) error {
	type place struct{ host, name string }
	taken := map[place]VM{}
	for _, c := range s.Clusters {
		for _, n := range c.Topology.Nodes {
			vm, host := VM{c.Name, n.Name}, n.Host
			if choice, ok := chosen[vm]; ok {
				host = choice.To
			}
			if host == "" || host == s.Host {
				continue
			}
			at := place{host, n.Name}
			other, clash := taken[at]
			if !clash {
				taken[at] = vm
				continue
			}
			if _, ok := chosen[vm]; !ok {
				vm, other = other, vm
			}
			if _, ok := chosen[vm]; ok {
				return fmt.Errorf("%s can't move to %s: it would be there beside %s, and a host can't have two VMs of one name", vm, host, other)
			}
		}
	}
	return nil
}

// Plan is a removal that may be made.
type Plan struct {
	Host     string
	Clusters []Change
	// Done are the choices an earlier run made, or that name a VM its cluster doesn't have.
	Done []Choice

	host *model.Host
	// secrets says the host has a secrets file to delete.
	secrets bool
	// clusters are all of the project's, as the plan leaves them.
	clusters map[string]*model.Cluster
	project  *model.Project
}

// Change is what the removal does to one cluster.
type Change struct {
	Cluster string
	Moves   []Move
	Drops   []VM
	// Disks name every disk that is lost with the host, those of moved VMs too.
	Disks []string
	// Forgotten is how many objects leave the state.
	Forgotten int
	// Unheld says why a state holds nothing of the VMs the file has on the host, or is empty.
	Unheld string
	// NoControlPlane is whether the removal drops the cluster's last control plane.
	NoControlPlane bool
	// EditsFile is whether the cluster's file still names the host; when it doesn't, only the state changes.
	EditsFile bool

	held *model.Cluster
	root tofu.Root
}

// Move is a VM's move, with the storage pools it needs on its new host.
type Move struct {
	Choice
	Pools []string
	// Exclusive is whether the VM's CPUs are pinned.
	Exclusive bool
}

// Decide plans the removal from what was seen and a choice for each VM, or refuses it. A Seen is planned with once: its clusters hold the change.
func (s Seen) Decide(choices []Choice) (Plan, error) {
	left, err := s.Undecided(choices)
	if err != nil {
		return Plan{}, err
	}
	if len(left) > 0 {
		return Plan{}, fmt.Errorf("no decision for %s", join(left))
	}
	p := Plan{Host: s.Host, host: s.host, secrets: s.secrets, clusters: map[string]*model.Cluster{}, project: s.Project}
	for _, c := range s.Clusters {
		p.clusters[c.Name] = c.held
		if !c.names(s.Host) && c.State.Objects == 0 {
			continue
		}
		change, err := c.change(s.Host, choices)
		if err != nil {
			return Plan{}, err
		}
		p.Clusters = append(p.Clusters, change)
	}
	for _, c := range choices {
		if !slices.ContainsFunc(p.Clusters, func(have Change) bool { return have.makes(c) }) {
			p.Done = append(p.Done, c)
		}
	}
	return p, nil
}

func (c Cluster) change(host string, choices []Choice) (Change, error) {
	change := Change{Cluster: c.Name, Forgotten: c.State.Objects, EditsFile: c.names(host), held: c.held, root: c.root}
	var controlPlanes, droppedControlPlanes int
	for _, n := range c.Topology.Nodes {
		if n.ControlPlane {
			controlPlanes++
		}
		if n.Host != host {
			continue
		}
		change.Disks = append(change.Disks, tofu.SystemDiskName(n.Name, host))
		pools := []string{n.StoragePool}
		for _, d := range n.DataDisks {
			change.Disks = append(change.Disks, tofu.DataDiskName(n.Name, d.Key, host))
			pools = append(pools, d.Pool)
		}
		vm := VM{c.Name, n.Name}
		choice := choices[slices.IndexFunc(choices, func(have Choice) bool { return have.VM == vm })]
		if choice.To != "" {
			change.Moves = append(change.Moves, Move{choice, pools, n.ExclusiveCPUs})
			continue
		}
		change.Drops = append(change.Drops, vm)
		if n.ControlPlane {
			droppedControlPlanes++
		}
	}
	change.NoControlPlane = droppedControlPlanes > 0 && droppedControlPlanes == controlPlanes
	switch {
	case len(change.Disks) == 0 || c.State.Objects > 0:
	case c.State.Empty:
		change.Unheld = "the OpenTofu state is empty: the cluster was never built, or this is not its state"
	default:
		change.Unheld = "the OpenTofu state holds nothing on " + host + ": an earlier run took it out, or it was never built"
	}
	for _, d := range c.State.Disks {
		if !slices.Contains(change.Disks, d) {
			change.Disks = append(change.Disks, d)
		}
	}
	if !change.EditsFile {
		return change, nil
	}
	if len(change.Drops) == len(c.Topology.Nodes) {
		return change, c.leftEmpty(host)
	}
	moves := map[string]string{}
	for _, m := range change.Moves {
		moves[m.Name] = m.To
	}
	if err := c.held.RemoveHost(host, moves); err != nil {
		return change, err
	}
	return change, c.held.Check()
}

// leftEmpty is the refusal to take the cluster's last VM out with the host; it names a VM to move instead, a control plane if there is one.
func (c Cluster) leftEmpty(host string) error {
	nodes := c.on(host)
	i := max(0, slices.IndexFunc(nodes, func(n topology.Node) bool { return n.ControlPlane }))
	vm := VM{c.Name, nodes[i].Name}
	without := "no VM"
	if !slices.ContainsFunc(c.Topology.Hosts, func(h string) bool { return h != host }) {
		without = "no host and no VM"
	}
	return fmt.Errorf("%s would be left with %s, and autark8s has no command to remove a cluster yet (https://github.com/a-h-i/autark8s/issues/932): "+
		"move a VM of it to another host first, as with --move %s=<host>; to add a server first: %s", c.Name, without, vm, addServerFirst)
}

func (c Change) makes(choice Choice) bool {
	return slices.Contains(c.Drops, choice.VM) ||
		slices.ContainsFunc(c.Moves, func(m Move) bool { return m.VM == choice.VM })
}

func join(vms []VM) string {
	names := make([]string, 0, len(vms))
	for _, vm := range vms {
		names = append(names, vm.String())
	}
	return strings.Join(names, ", ")
}

// Warning is the line about a host without VMs that still answers, or empty.
func (s Seen) Warning() string {
	if !s.Answers || len(s.VMs()) > 0 {
		return ""
	}
	return fmt.Sprintf("warning: the server still answers at %s: removing it here does not wipe it, and `host wipe` no longer works once its file is gone. "+
		"If it is not wiped yet, follow %s first", s.Address, retireHost)
}
