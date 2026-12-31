// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package upgrade

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
	"golang.org/x/mod/semver"
)

// maxKubeletSkew is how many minors a kubelet may be older than an API server.
const maxKubeletSkew = 3

// Skew is what a sync read of the versions its cluster runs, beside what its plan does to the nodes.
type Skew struct {
	Cluster, File string
	// Made are the nodes the plan installs anew, Changed those it gives another machine config.
	Made, Changed []string
	// Lost are the nodes whose VM is gone that the plan makes or starts again.
	Lost []string
	// NoQuorum is whether etcd is healthy on half of the control planes or fewer; it is read only where an upgrade is due.
	NoQuorum bool
	// MadeControlPlanes are the control planes among Made.
	MadeControlPlanes []string
	// Nodes are those that answered, and Silent those that did not, both in the order of the cluster's file.
	Nodes  []Running
	Silent []Silent
}

// Running is the versions a node's machine config names, each with its leading v.
type Running struct {
	Name    string
	Kubelet string
	// APIServer, ControllerManager and Scheduler are empty on a worker.
	APIServer, ControllerManager, Scheduler string
}

// Silent is a node that gave no version.
type Silent struct{ Name, Address string }

func (r Running) versions() []string {
	return slices.DeleteFunc([]string{r.Kubelet, r.APIServer, r.ControllerManager, r.Scheduler}, func(v string) bool { return v == "" })
}

// Planned is what a plan does to the cluster's nodes, by name.
type Planned struct{ Made, Added, Changed, Lost []string }

// ReadSkew asks every node of the cluster that the plan does not make, all at once and one time each, for its machine config,
// and etcd for its health where an upgrade is due.
func ReadSkew(ctx context.Context, env tool.Env, talosconfig string, cluster topology.Cluster, plan Planned) Skew {
	made, changed := plan.Made, plan.Changed
	var asked []topology.Node
	var madeControlPlanes []string
	for _, n := range cluster.Nodes {
		if !slices.Contains(made, n.Name) {
			asked = append(asked, n)
		} else if n.ControlPlane {
			madeControlPlanes = append(madeControlPlanes, n.Name)
		}
	}
	answers := make([]Running, len(asked))
	answered := make([]bool, len(asked))
	var wait sync.WaitGroup
	for i, n := range asked {
		wait.Go(func() {
			limited, cancel := context.WithTimeout(ctx, AnswerLimit)
			defer cancel()
			raw, err := env.Output(limited, nil, "talosctl", "--talosconfig", talosconfig, "--nodes", cluster.Address(n), "get", "machineconfig", "v1alpha1", "--output", "yaml")
			if err == nil {
				answers[i], answered[i] = running(raw, n.ControlPlane)
				answers[i].Name = n.Name
			}
		})
	}
	wait.Wait()
	s := Skew{Cluster: cluster.Name, File: withV(cluster.KubernetesVersion), Made: made, Changed: changed, Lost: plan.Lost, MadeControlPlanes: madeControlPlanes}
	for i, n := range asked {
		if answered[i] {
			s.Nodes = append(s.Nodes, answers[i])
		} else {
			s.Silent = append(s.Silent, Silent{n.Name, cluster.Address(n)})
		}
	}
	if s.due() && len(s.Lost) == 0 {
		s.NoQuorum = !quorum(ctx, env, talosconfig, cluster, plan.Added)
	}
	return s
}

// quorum says whether etcd is healthy on more than half of the control planes not added; one alone has none to lose.
func quorum(ctx context.Context, env tool.Env, talosconfig string, cluster topology.Cluster, added []string) bool {
	var addresses []string
	for _, n := range cluster.Nodes {
		if n.ControlPlane && !slices.Contains(added, n.Name) {
			addresses = append(addresses, cluster.Address(n))
		}
	}
	if len(addresses) < 2 {
		return true
	}
	healthy := 0
	for _, etcd := range EtcdHealth(ctx, env, talosconfig, addresses) {
		if etcd.Healthy {
			healthy++
		}
	}
	return 2*healthy > len(addresses)
}

// Upgrades says whether the upgrade is to run before the plan is applied.
func (s Skew) Upgrades() bool { return s.due() && len(s.Lost) == 0 && !s.NoQuorum }

// From are the versions the answering nodes run beside the file's, as a sentence names them.
func (s Skew) From() string { return list(versions(s.Nodes, s.File)) }

// HeldFix is the way on where a change of the plan may fix what failed the dry run and waits for the upgrade, or "".
func (s Skew) HeldFix() string {
	runs := versions(s.Nodes, "")
	if len(s.Changed) == 0 || len(runs) != 1 {
		return ""
	}
	return fmt.Sprintf("this plan's machine config changes wait for the upgrade. If one of them fixes what talosctl said, "+
		"set kubernetes_version back to %s and sync, then set it forward and sync again", runs[0])
}

// due says whether only the upgrade keeps the answering nodes, and what the plan gives them, from the file's version.
func (s Skew) due() bool {
	if len(s.Nodes) == 0 || s.newer() || s.skips() {
		return false
	}
	all := versions(s.Nodes, "")
	if len(s.Made) == 0 && len(s.Changed) == 0 {
		return all[0] != s.File
	}
	// Within a minor the policy lets a made or changed node have the file's version at once.
	return semver.MajorMinor(all[0]) != semver.MajorMinor(s.File)
}

// newer says whether a node runs a newer version than the file's.
func (s Skew) newer() bool {
	all := versions(s.Nodes, "")
	return len(all) > 0 && semver.Compare(all[len(all)-1], s.File) > 0
}

// skips says whether the file is two minors or more ahead of what an upgrade would start from.
func (s Skew) skips() bool {
	return len(s.Nodes) > 0 && !s.newer() && minor(s.File)-minor(s.upgradesFrom()) > 1
}

// running reads the Kubernetes images' tags in what `talosctl get` printed, and whether it found each the node has.
func running(raw []byte, controlPlane bool) (Running, bool) {
	var resource struct{ Spec string }
	printed, err := yamledit.Parse(raw)
	if err != nil || printed.Docs()[0].Decode(&resource) != nil {
		return Running{}, false
	}
	config, err := yamledit.Parse([]byte(resource.Spec))
	if err != nil {
		return Running{}, false
	}
	tags := map[string]string{}
	for _, part := range config.Docs() {
		var document struct {
			Kind  string
			Image any
		}
		if part.Decode(&document) != nil {
			return Running{}, false
		}
		if image, ok := document.Image.(string); ok {
			tags[document.Kind] = tag(image)
		}
	}
	r := Running{Kubelet: tags["KubeletConfig"]}
	if controlPlane {
		r.APIServer, r.ControllerManager, r.Scheduler = tags["KubeAPIServerConfig"], tags["KubeControllerManagerConfig"], tags["KubeSchedulerConfig"]
		return r, r.Kubelet != "" && r.APIServer != "" && r.ControllerManager != "" && r.Scheduler != ""
	}
	return r, r.Kubelet != ""
}

// tag is an image's tag with a leading v, or "" when it has none that is a version.
func tag(image string) string {
	image, _, _ = strings.Cut(image, "@")
	_, t, _ := strings.Cut(image[strings.LastIndex(image, "/")+1:], ":")
	if v := withV(t); semver.IsValid(v) {
		return v
	}
	return ""
}

// Lines name each node that was not checked, and of a plan that is neither refused nor held for the upgrade, the nodes it
// moves to the file's version and those it leaves behind.
func (s Skew) Lines() []string {
	if len(s.Nodes) == 0 {
		return []string{fmt.Sprintf("could not read the Kubernetes version of any node of %s: this plan is not checked against it.", s.Cluster)}
	}
	var lines []string
	for _, n := range s.Silent {
		lines = append(lines, fmt.Sprintf("could not read the Kubernetes version of %s: not checked.", Named(n.Name, n.Address)))
	}
	if s.Upgrades() || s.Refusal() != nil {
		return lines
	}
	if moved := s.moved(); len(moved) > 0 {
		together := ""
		if slices.ContainsFunc(moved, func(n Running) bool { return n.APIServer != "" }) {
			together = ", all at once: the API may not answer for a few seconds"
		}
		lines = append(lines, fmt.Sprintf("this plan also moves %s from Kubernetes %s to %s%s. `autark8s cluster upgrade %s` does it in order.",
			list(names(moved)), list(versions(moved, s.File)), s.File, together, s.Cluster))
	}
	switch left := s.left(); {
	case s.due() && s.NoQuorum:
		lines = append(lines, fmt.Sprintf("etcd of %s has no quorum, so this sync does not upgrade: run `autark8s cluster upgrade %s` once etcd is recovered", s.Cluster, s.Cluster))
	case len(left) > 0:
		lines = append(lines, fmt.Sprintf("this plan does not bring %s to Kubernetes %s: run `autark8s cluster upgrade %s` after it", list(names(left)), s.File, s.Cluster))
	}
	return lines
}

// left are the answering nodes the plan does not bring to the file's version, where `cluster upgrade` can.
func (s Skew) left() []Running {
	if slices.ContainsFunc(versions(s.Nodes, ""), func(v string) bool { return semver.Compare(semver.MajorMinor(v), semver.MajorMinor(s.File)) > 0 }) {
		return nil
	}
	var left []Running
	for _, n := range s.Nodes {
		if !slices.Contains(s.Changed, n.Name) && slices.ContainsFunc(n.versions(), func(v string) bool { return v != s.File }) {
			left = append(left, n)
		}
	}
	return left
}

// Refusal is why the plan can't be applied as it is and no upgrade runs first, or nil. With no node answering it is nil.
func (s Skew) Refusal() error {
	if len(s.Nodes) == 0 || s.Upgrades() {
		return nil
	}
	if s.newer() && len(s.Made) == 0 && len(s.Changed) == 0 {
		return s.refuseGoingBack()
	}
	var refusals []error
	for _, refusal := range []string{s.refuseChange(), s.refuseNewerKubelet(), s.refuseOlderKubelet(), s.refuseOlderServer(), s.refuseAPIServerSkew()} {
		if refusal != "" {
			refusals = append(refusals, errors.New(refusal))
		}
	}
	if len(refusals) == 0 && s.skips() {
		way, _ := s.wayOn("", "")
		return fmt.Errorf("%s runs Kubernetes %s and its file says %s. %s", s.Cluster, list(versions(s.Nodes, "")), s.File, way)
	}
	return errors.Join(refusals...)
}

// refuseGoingBack refuses a plan that makes and changes no node while one is newer than the file.
func (s Skew) refuseGoingBack() error {
	runs := versions(s.Nodes, "")
	newest := runs[len(runs)-1]
	way, _ := s.wayOn("", ", then sync again.")
	if semver.MajorMinor(newest) == semver.MajorMinor(s.File) {
		way = fmt.Sprintf("To keep what runs, %s, then sync again.", s.setNewest())
		if len(s.Lost) == 0 {
			way += fmt.Sprintf(" To go back to %s, run `autark8s cluster upgrade %s`.", s.File, s.Cluster)
		}
	}
	return fmt.Errorf("%s runs Kubernetes %s and its file says %s. This plan changes no node, so it would not take them back. %s", s.Cluster, list(runs), s.File, way)
}

// setNewest is the change of the file that names what the newest node runs.
func (s Skew) setNewest() string {
	all := versions(s.Nodes, "")
	return fmt.Sprintf("set kubernetes_version to %s (the newest the nodes run)", all[len(all)-1])
}

// blocked is why no upgrade runs where one is due, or "", and what the way on then ends in.
func (s Skew) blocked() (without, once string) {
	switch {
	case !s.due():
		return "", ""
	case len(s.Lost) > 0:
		return list(s.Lost), ""
	case s.NoQuorum:
		return "an etcd quorum", " once etcd is recovered"
	}
	return "", ""
}

// servers are the API servers' versions, each once and the oldest first.
func (s Skew) servers() []string {
	var servers []string
	for _, n := range s.Nodes {
		if n.APIServer != "" {
			servers = append(servers, n.APIServer)
		}
	}
	return sorted(servers)
}

// refuseChange refuses a changed machine config of a node on another minor than the file's.
func (s Skew) refuseChange() string {
	otherMinor := func(n Running) bool {
		return slices.ContainsFunc(n.versions(), func(v string) bool { return semver.MajorMinor(v) != semver.MajorMinor(s.File) })
	}
	moved := s.moved()
	if !slices.ContainsFunc(moved, otherMinor) {
		return ""
	}
	runs := versions(s.Nodes, "")
	then := ", then sync again."
	if semver.MajorMinor(runs[0]) != semver.MajorMinor(runs[len(runs)-1]) {
		then = fmt.Sprintf(", run `autark8s cluster upgrade %s`, then sync again.", s.Cluster)
	}
	way, _ := s.wayOn(fmt.Sprintf("Run `autark8s cluster upgrade %s` first, which upgrades in order, then sync again.", s.Cluster), then)
	if without, once := s.blocked(); without != "" {
		way = fmt.Sprintf("No upgrade runs without %s: take the change of the machine configs out, sync, then put it back and sync again%s.", without, once)
	}
	return fmt.Sprintf("%s runs Kubernetes %s and its file says %s, another minor. This plan would give %s %s at once and in no order. %s",
		s.Cluster, list(runs), s.File, list(names(moved)), s.File, way)
}

// refuseNewerKubelet refuses a made node whose kubelet would be a minor newer than an API server.
func (s Skew) refuseNewerKubelet() string {
	return s.refuseJoin(s.Made, func(behind int) bool { return behind < 0 }, "A kubelet must not be a minor newer than an API server.",
		fmt.Sprintf("Run `autark8s cluster upgrade %s` first, then sync again.", s.Cluster))
}

// refuseOlderKubelet refuses a made node whose kubelet would be too many minors older than an API server.
func (s Skew) refuseOlderKubelet() string {
	// The file is behind such a server, so the way on is never the one for a file ahead.
	return s.refuseJoin(s.Made, func(behind int) bool { return behind > maxKubeletSkew }, "A kubelet must not be more than three minors older than an API server.", "")
}

// refuseOlderServer refuses a made control plane that would be a minor older than a running kubelet.
func (s Skew) refuseOlderServer() string {
	var newer []Running
	for _, n := range s.Nodes {
		if minor(n.Kubelet) > minor(s.File) {
			newer = append(newer, n)
		}
	}
	return s.joinRefusal(s.MadeControlPlanes, newer, func(n Running) string { return n.Kubelet }, "the kubelet",
		"A kubelet must not be a minor newer than an API server.", "")
}

// refuseAPIServerSkew refuses a made control plane whose API server would be more than one minor older than another.
func (s Skew) refuseAPIServerSkew() string {
	// An API server that much older than another is refused as a kubelet newer than one.
	return s.refuseJoin(s.MadeControlPlanes, func(behind int) bool { return behind > 1 }, "The API servers of a cluster must be within one minor.", "")
}

// refuseJoin refuses a plan that makes joining while breaks holds for how many minors newer than the file an API server is.
func (s Skew) refuseJoin(joining []string, breaks func(behind int) bool, rule, ahead string) string {
	var servers []Running
	for _, n := range s.Nodes {
		if n.APIServer != "" && breaks(minor(n.APIServer)-minor(s.File)) {
			servers = append(servers, n)
		}
	}
	return s.joinRefusal(joining, servers, func(n Running) string { return n.APIServer }, "the API server", rule, ahead)
}

// joinRefusal words why joining can't be made beside nodes, whose component runs what version says, or "" with neither.
func (s Skew) joinRefusal(joining []string, nodes []Running, version func(Running) string, component, rule, ahead string) string {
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
	way, upgrades := s.wayOn(ahead, ", then sync again.")
	if without, once := s.blocked(); without != "" {
		way = fmt.Sprintf("No upgrade runs without %s: set kubernetes_version back to %s, sync, then set it forward and sync again%s.", without, s.servers()[0], once)
	} else if upgrades {
		// A lost node does not answer, so no upgrade runs until it is made again.
		way += fmt.Sprintf(" If a node the plan makes was lost, set kubernetes_version back to %s, sync, then set it forward and upgrade.", s.servers()[0])
	}
	return fmt.Sprintf("%s would join on Kubernetes %s while %s %s %s of %s. %s %s",
		list(joining), s.File, list(names(nodes)), verb, component, list(sorted(found)), rule, way)
}

// wayOn is ahead where upgrade can reach the file's version, and else what to set it to; upgrades is whether it has one run first.
func (s Skew) wayOn(ahead, then string) (way string, upgrades bool) {
	all := versions(s.Nodes, "")
	newest := all[len(all)-1]
	if semver.Compare(semver.MajorMinor(newest), semver.MajorMinor(s.File)) <= 0 {
		from := s.upgradesFrom()
		if minor(s.File)-minor(from) <= 1 {
			return ahead, true
		}
		return fmt.Sprintf("`autark8s cluster upgrade` skips no minor: set kubernetes_version to a version of %s.%d, run `autark8s cluster upgrade %s`, and go on from there.",
			semver.Major(from), minor(from)+1, s.Cluster), true
	}
	return fmt.Sprintf("`autark8s cluster upgrade` does not go back a minor: %s%s", s.setNewest(), then), false
}

// upgradesFrom is the oldest control plane component's version, as talosctl upgrades from, or the oldest of all with none.
func (s Skew) upgradesFrom() string {
	var components []string
	for _, n := range s.Nodes {
		if n.APIServer != "" {
			components = append(components, n.APIServer, n.ControllerManager, n.Scheduler)
		}
	}
	if len(components) == 0 {
		return versions(s.Nodes, "")[0]
	}
	return sorted(components)[0]
}

// moved are the answering nodes the plan changes that do not run the file's version.
func (s Skew) moved() []Running {
	var moved []Running
	for _, n := range s.Nodes {
		if slices.Contains(s.Changed, n.Name) && slices.ContainsFunc(n.versions(), func(v string) bool { return v != s.File }) {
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
