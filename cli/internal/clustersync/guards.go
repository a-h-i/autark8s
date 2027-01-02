// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/a-h-i/autark8s/cli/internal/tofu"
)

// maxKubeletSkew is how many minors a kubelet may be older than an API server.
const maxKubeletSkew = 3

// Refusal is what the guards say of the facts as an upgrade leaves them, before the question.
func (f Facts) Refusal() error {
	if f.Upgrades() {
		f = upgraded(f)
	}
	return refusal(f)
}

// refusal asks the guards on versions in their precedence; those on the machines are joined, and no node answering refuses nothing.
func refusal(f Facts) error {
	if len(f.Nodes) == 0 {
		return nil
	}
	if err := fileBehind(f); err != nil {
		return err
	}
	if err := errors.Join(minorByOrder(f), versionPolicy(f)); err != nil {
		return err
	}
	return skippedMinor(f)
}

// fileBehind refuses a plan that makes and changes no node while one is newer than the file.
func fileBehind(f Facts) error {
	if !f.newer() || len(f.Machines.Made) > 0 || len(f.Machines.Changed) > 0 {
		return nil
	}
	runs := versions(f.Nodes, "")
	newest := runs[len(runs)-1]
	way, _ := f.wayOn("", ", then sync again.")
	if semver.MajorMinor(newest) == semver.MajorMinor(f.File) {
		way = fmt.Sprintf("To keep what runs, %s, then sync again.", f.setNewest())
		if len(f.Machines.Lost) == 0 {
			way += fmt.Sprintf(" To go back to %s, run `autark8s cluster upgrade %s`.", f.File, f.Cluster)
		}
	}
	return fmt.Errorf("%s runs Kubernetes %s and its file says %s. This plan changes no node, so it would not take them back. %s", f.Cluster, list(runs), f.File, way)
}

// skippedMinor refuses a file two minors or more ahead of what an upgrade would start from.
func skippedMinor(f Facts) error {
	if !f.skips() {
		return nil
	}
	way, _ := f.wayOn("", "")
	return fmt.Errorf("%s runs Kubernetes %s and its file says %s. %s", f.Cluster, list(versions(f.Nodes, "")), f.File, way)
}

// keepsDNS refuses a plan that deletes DNS autark8s didn't make, naming each resource and the way through.
func keepsDNS(cluster string, deleted []tofu.DeletedDNS) error {
	if len(deleted) == 0 {
		return nil
	}
	var named []string
	for _, d := range deleted {
		if d.Zone != "" {
			named = append(named, d.Address+" on "+d.Zone)
		} else {
			named = append(named, d.Address)
		}
	}
	return fmt.Errorf("the plan deletes DNS autark8s doesn't own: %s; if you mean it, apply it by hand with `autark8s cluster tofu %s -- apply`", strings.Join(named, ", "), cluster)
}

// setNewest is the change of the file that names what the newest node runs.
func (f Facts) setNewest() string {
	all := versions(f.Nodes, "")
	return fmt.Sprintf("set kubernetes_version to %s (the newest the nodes run)", all[len(all)-1])
}

// blocked is why no upgrade runs where one is due, or "", and what the way on then ends in.
func (f Facts) blocked() (without, once string) {
	switch {
	case !f.due():
		return "", ""
	case len(f.Machines.Lost) > 0:
		return list(f.Machines.Lost), ""
	case f.Quorum.Lost():
		return "an etcd quorum", " once etcd is recovered"
	case !f.Quorum.HasMajority():
		return "a verified etcd quorum", " once the voters can be checked"
	}
	return "", ""
}

// servers are the API servers' versions, each once and the oldest first.
func (f Facts) servers() []string {
	var servers []string
	for _, n := range f.Nodes {
		if n.APIServer != "" {
			servers = append(servers, n.APIServer)
		}
	}
	return sorted(servers)
}

// minorByOrder refuses a plan that moves a running node to another minor, which only the upgrade does, node by node.
func minorByOrder(f Facts) error {
	otherMinor := func(n Running) bool {
		return slices.ContainsFunc(n.versions(), func(v string) bool { return semver.MajorMinor(v) != semver.MajorMinor(f.File) })
	}
	moved := f.moved()
	if !slices.ContainsFunc(moved, otherMinor) {
		return nil
	}
	runs := versions(f.Nodes, "")
	then := ", then sync again."
	if semver.MajorMinor(runs[0]) != semver.MajorMinor(runs[len(runs)-1]) {
		then = fmt.Sprintf(", run `autark8s cluster upgrade %s`, then sync again.", f.Cluster)
	}
	way, _ := f.wayOn(fmt.Sprintf("Run `autark8s cluster upgrade %s` first, which upgrades in order, then sync again.", f.Cluster), then)
	if without, once := f.blocked(); without != "" {
		way = fmt.Sprintf("No upgrade runs without %s: take the change of the machine configs out, sync, then put it back and sync again%s.", without, once)
	}
	return fmt.Errorf("%s runs Kubernetes %s and its file says %s, another minor. This plan would give %s %s at once and in no order. %s",
		f.Cluster, list(runs), f.File, list(names(moved)), f.File, way)
}

// joining lists nodes that get the file's version without reporting their own, and the control planes among them.
func (f Facts) joining() (nodes, planes []string) {
	nodes, planes = slices.Clone(f.Machines.Made), slices.Clone(f.madeControlPlanes)
	for _, node := range f.Silent {
		if !slices.Contains(f.Machines.Changed, node.Name) {
			continue
		}
		nodes = append(nodes, node.Name)
		if node.controlPlane {
			planes = append(planes, node.Name)
		}
	}
	slices.Sort(nodes)
	slices.Sort(planes)
	return nodes, planes
}

// versionPolicy refuses versions Kubernetes does not support beside what runs.
func versionPolicy(f Facts) error {
	joining, planes := f.joining()
	var broken []error
	for _, refusal := range []string{f.refuseNewerKubelet(joining), f.refuseOlderKubelet(joining), f.refuseOlderServer(planes), f.refuseAPIServerSkew(planes)} {
		if refusal != "" {
			broken = append(broken, errors.New(refusal))
		}
	}
	return errors.Join(broken...)
}

func (f Facts) refuseNewerKubelet(joining []string) string {
	return f.refuseJoin(joining, func(behind int) bool { return behind < 0 }, "A kubelet must not be a minor newer than an API server.",
		fmt.Sprintf("Run `autark8s cluster upgrade %s` first, then sync again.", f.Cluster))
}

// refuseOlderKubelet refuses a joining node whose kubelet would be too many minors older than an API server.
func (f Facts) refuseOlderKubelet(joining []string) string {
	// The file is behind such a server, so the way on is never the one for a file ahead.
	return f.refuseJoin(joining, func(behind int) bool { return behind > maxKubeletSkew }, "A kubelet must not be more than three minors older than an API server.", "")
}

// refuseOlderServer refuses a joining control plane that would be a minor older than a running kubelet.
func (f Facts) refuseOlderServer(planes []string) string {
	var newer []Running
	for _, n := range f.Nodes {
		if minor(n.Kubelet) > minor(f.File) {
			newer = append(newer, n)
		}
	}
	return f.joinRefusal(planes, newer, func(n Running) string { return n.Kubelet }, "the kubelet",
		"A kubelet must not be a minor newer than an API server.", "")
}

// refuseAPIServerSkew refuses a joining control plane whose API server would be more than one minor older than another.
func (f Facts) refuseAPIServerSkew(planes []string) string {
	// An API server that much older than another is refused as a kubelet newer than one.
	return f.refuseJoin(planes, func(behind int) bool { return behind > 1 }, "The API servers of a cluster must be within one minor.", "")
}

// refuseJoin refuses a plan that makes joining while breaks holds for how many minors newer than the file an API server is.
func (f Facts) refuseJoin(joining []string, breaks func(behind int) bool, rule, ahead string) string {
	var servers []Running
	for _, n := range f.Nodes {
		if n.APIServer != "" && breaks(minor(n.APIServer)-minor(f.File)) {
			servers = append(servers, n)
		}
	}
	return f.joinRefusal(joining, servers, func(n Running) string { return n.APIServer }, "the API server", rule, ahead)
}

// joinRefusal words why joining can't be made beside nodes, whose component runs what version says, or "" with neither.
func (f Facts) joinRefusal(joining []string, nodes []Running, version func(Running) string, component, rule, ahead string) string {
	if len(joining) == 0 || len(nodes) == 0 {
		return ""
	}
	var found []string
	for _, n := range nodes {
		found = append(found, version(n))
	}
	verb := "run"
	if len(nodes) == 1 {
		verb = "runs"
	}
	way, upgrades := f.wayOn(ahead, ", then sync again.")
	if without, once := f.blocked(); without != "" {
		way = fmt.Sprintf("No upgrade runs without %s: set kubernetes_version back to %s, sync, then set it forward and sync again%s.", without, f.servers()[0], once)
	} else if upgrades {
		// A lost node does not answer, so no upgrade runs until it is made again.
		way += fmt.Sprintf(" If a node the plan makes was lost, set kubernetes_version back to %s, sync, then set it forward and upgrade.", f.servers()[0])
	}
	return fmt.Sprintf("%s would join on Kubernetes %s while %s %s %s of %s. %s %s",
		list(joining), f.File, list(names(nodes)), verb, component, list(sorted(found)), rule, way)
}

// wayOn is ahead where upgrade can reach the file's version, and else what to set it to; upgrades is whether it has one run first.
func (f Facts) wayOn(ahead, then string) (way string, upgrades bool) {
	all := versions(f.Nodes, "")
	newest := all[len(all)-1]
	if semver.Compare(semver.MajorMinor(newest), semver.MajorMinor(f.File)) <= 0 {
		from := f.upgradesFrom()
		if minor(f.File)-minor(from) <= 1 {
			return ahead, true
		}
		return fmt.Sprintf("`autark8s cluster upgrade` skips no minor: set kubernetes_version to a version of %s.%d, run `autark8s cluster sync %s`, and go on from there.",
			semver.Major(from), minor(from)+1, f.Cluster), true
	}
	return fmt.Sprintf("`autark8s cluster upgrade` does not go back a minor: %s%s", f.setNewest(), then), false
}

// upgradesFrom is the oldest control plane component's version, as talosctl upgrades from, or the oldest of all with none.
func (f Facts) upgradesFrom() string {
	var components []string
	for _, n := range f.Nodes {
		if n.APIServer != "" {
			components = append(components, n.APIServer, n.ControllerManager, n.Scheduler)
		}
	}
	if len(components) == 0 {
		return versions(f.Nodes, "")[0]
	}
	return sorted(components)[0]
}
