// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/a-h-i/autark8s/cli/internal/clusterhealth"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
	"github.com/a-h-i/autark8s/cli/internal/upgrade"
)

// Facts is what a sync read. They hold no secret and are never changed: what a step does to them makes new ones.
type Facts struct {
	Cluster, File string
	// DNS, Files and VMs are whether the sync has such changes to make.
	DNS, Files, VMs bool
	// Machines is what OpenTofu's plan does to the nodes.
	Machines tofu.Machines
	// Quorum is read only when an upgrade is due and no node was lost.
	Quorum clusterhealth.Quorum
	// Nodes are those that answered, and Silent those that did not, both in the order of the cluster's file.
	Nodes  []Running
	Silent []Silent
	// madeControlPlanes are the control planes among the made nodes.
	madeControlPlanes []string
}

// Running is the versions a node's machine config names, each with its leading v.
type Running struct {
	Name    string
	Kubelet string
	// APIServer, ControllerManager and Scheduler are empty on a worker.
	APIServer, ControllerManager, Scheduler string
}

// Silent is a node that gave no version.
type Silent struct {
	Name, Address string
	controlPlane  bool
}

func (r Running) versions() []string {
	return slices.DeleteFunc([]string{r.Kubelet, r.APIServer, r.ControllerManager, r.Scheduler}, func(v string) bool { return v == "" })
}

// timeline is the facts of one run in their order: those its plan was made from, then those after each step that changed them.
type timeline struct{ snapshots []Facts }

func (t *timeline) newest() Facts { return t.snapshots[len(t.snapshots)-1] }

func (t *timeline) add(f Facts) { t.snapshots = append(t.snapshots, f) }

// upgraded is the facts once Kubernetes is upgraded: every node that answered runs the file's version.
func upgraded(f Facts) Facts {
	nodes := make([]Running, len(f.Nodes))
	for i, n := range f.Nodes {
		nodes[i] = Running{Name: n.Name, Kubelet: f.File}
		if n.APIServer != "" {
			nodes[i].APIServer, nodes[i].ControllerManager, nodes[i].Scheduler = f.File, f.File, f.File
		}
	}
	f.Nodes = nodes
	return f
}

// Upgrades says whether Kubernetes is upgraded before the other changes.
func (f Facts) Upgrades() bool { return f.needsQuorum() && f.Quorum.HasMajority() }

func (f Facts) needsQuorum() bool { return f.due() && len(f.Machines.Lost) == 0 }

// From are the versions the answering nodes run beside the file's, as a sentence names them.
func (f Facts) From() string { return list(versions(f.Nodes, f.File)) }

// heldFix is the way on where a change of the plan may fix what failed the dry run and waits for the upgrade, or "".
func (f Facts) heldFix() string {
	runs := versions(f.Nodes, "")
	if len(f.Machines.Changed) == 0 || len(runs) != 1 {
		return ""
	}
	return fmt.Sprintf("this plan's machine config changes wait for the upgrade. If one of them fixes what talosctl said, "+
		"set kubernetes_version back to %s and sync, then set it forward and sync again", runs[0])
}

// due says whether only the upgrade keeps the answering nodes, and what the plan gives them, from the file's version.
func (f Facts) due() bool {
	if len(f.Nodes) == 0 || f.newer() || f.skips() {
		return false
	}
	all := versions(f.Nodes, "")
	if len(f.Machines.Made) == 0 && len(f.Machines.Changed) == 0 {
		return all[0] != f.File
	}
	// Within a minor the policy lets a made or changed node have the file's version at once.
	return semver.MajorMinor(all[0]) != semver.MajorMinor(f.File)
}

// newer says whether a node runs a newer version than the file's.
func (f Facts) newer() bool {
	all := versions(f.Nodes, "")
	return len(all) > 0 && semver.Compare(all[len(all)-1], f.File) > 0
}

// skips says whether the file is two minors or more ahead of what an upgrade would start from.
func (f Facts) skips() bool {
	return len(f.Nodes) > 0 && !f.newer() && minor(f.File)-minor(f.upgradesFrom()) > 1
}

// Lines name the nodes that were not checked, and those an allowed plan moves to the file's version or leaves behind.
func (f Facts) Lines() []string {
	if f.Machines.NewCluster {
		return nil
	}
	if len(f.Nodes) == 0 {
		return []string{fmt.Sprintf("could not read the Kubernetes version of any node of %s: this plan is not checked against it.", f.Cluster)}
	}
	var lines []string
	for _, n := range f.Silent {
		lines = append(lines, fmt.Sprintf("could not read the Kubernetes version of %s: not checked.", upgrade.Named(n.Name, n.Address)))
	}
	if f.Upgrades() {
		return lines
	}
	lines = append(lines, quorumProblems(f.Quorum)...)
	if refusal(f) != nil {
		return lines
	}
	if moved := f.moved(); len(moved) > 0 {
		together := ""
		if slices.ContainsFunc(moved, func(n Running) bool { return n.APIServer != "" }) {
			together = ", all at once: the API may not answer for a few seconds"
		}
		lines = append(lines, fmt.Sprintf("this plan also moves %s from Kubernetes %s to %s%s. `autark8s cluster upgrade %s` does it in order.",
			list(names(moved)), list(versions(moved, f.File)), f.File, together, f.Cluster))
	}
	switch left := f.left(); {
	case f.due() && len(f.Machines.Lost) > 0:
		lines = append(lines, fmt.Sprintf("this sync brings back %s first. To upgrade %s to Kubernetes %s, run `autark8s cluster sync %s` again once all nodes are ready.",
			list(f.Machines.Lost), list(names(left)), f.File, f.Cluster))
	case f.needsQuorum():
		lines = append(lines, withoutQuorum(f.Quorum, f.Cluster, "sync", ", so this sync does not upgrade"))
	case len(left) > 0:
		lines = append(lines, fmt.Sprintf("this plan does not bring %s to Kubernetes %s: run `autark8s cluster upgrade %s` after it", list(names(left)), f.File, f.Cluster))
	}
	return lines
}

func quorumProblems(q clusterhealth.Quorum) []string {
	var lines []string
	for _, problem := range q.Problems {
		line := problem.Reason
		if problem.Name != "" {
			line = upgrade.Named(problem.Name, problem.Address) + ": " + line
		}
		lines = append(lines, line)
	}
	return lines
}

func withoutQuorum(q clusterhealth.Quorum, cluster, command, clause string) string {
	reason, when := "could not verify etcd quorum on "+cluster, "once the voters can be checked"
	if q.Lost() {
		reason, when = "etcd of "+cluster+" has no quorum", "once etcd is recovered"
	}
	return fmt.Sprintf("%s: run `autark8s cluster %s %s` again %s", reason+clause, command, cluster, when)
}

// left are the answering nodes the plan does not bring to the file's version, where `cluster upgrade` can.
func (f Facts) left() []Running {
	if slices.ContainsFunc(versions(f.Nodes, ""), func(v string) bool { return semver.Compare(semver.MajorMinor(v), semver.MajorMinor(f.File)) > 0 }) {
		return nil
	}
	var left []Running
	for _, n := range f.Nodes {
		if !slices.Contains(f.Machines.Changed, n.Name) && slices.ContainsFunc(n.versions(), func(v string) bool { return v != f.File }) {
			left = append(left, n)
		}
	}
	return left
}

// moved are the answering nodes the plan changes that do not run the file's version.
func (f Facts) moved() []Running {
	var moved []Running
	for _, n := range f.Nodes {
		if slices.Contains(f.Machines.Changed, n.Name) && slices.ContainsFunc(n.versions(), func(v string) bool { return v != f.File }) {
			moved = append(moved, n)
		}
	}
	return moved
}

func names(nodes []Running) []string {
	var names []string
	for _, n := range nodes {
		names = append(names, n.Name)
	}
	return names
}

// versions are what the nodes run, without but, each once and the oldest first.
func versions(nodes []Running, but string) []string {
	var all []string
	for _, n := range nodes {
		all = append(all, n.versions()...)
	}
	return sorted(slices.DeleteFunc(all, func(v string) bool { return v == but }))
}

func sorted(versions []string) []string {
	slices.SortFunc(versions, semver.Compare)
	return slices.Compact(versions)
}

// minor is the minor number of a valid version with a leading v.
func minor(version string) int {
	_, number, _ := strings.Cut(semver.MajorMinor(version), ".")
	n, _ := strconv.Atoi(number)
	return n
}

// list names the items in a sentence: "a", "a and b", "a, b and c".
func list(items []string) string {
	last := len(items) - 1
	if last < 1 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:last], ", ") + " and " + items[last]
}
