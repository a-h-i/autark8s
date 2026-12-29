// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package upgrade

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/mod/semver"
	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// maxKubeletSkew is how many minors a kubelet may be older than an API server.
const maxKubeletSkew = 3

// Skew is what a sync read before a plan that gives a node the file's Kubernetes version.
type Skew struct {
	Cluster, File string
	// Made are the nodes the plan installs anew, Changed those it gives another machine config.
	Made, Changed []string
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

// ReadSkew asks every node of the cluster that the plan does not make, all at once and one time each, for its machine config.
func ReadSkew(ctx context.Context, env tool.Env, talosconfig string, cluster topology.Cluster, made, changed []string) Skew {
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
	s := Skew{Cluster: cluster.Name, File: withV(cluster.KubernetesVersion), Made: made, Changed: changed, MadeControlPlanes: madeControlPlanes}
	for i, n := range asked {
		if answered[i] {
			s.Nodes = append(s.Nodes, answers[i])
		} else {
			s.Silent = append(s.Silent, Silent{n.Name, cluster.Address(n)})
		}
	}
	return s
}

// running reads the Kubernetes images' tags in what `talosctl get` printed, and whether it found each the node has.
func running(raw []byte, controlPlane bool) (Running, bool) {
	var resource struct{ Spec string }
	if yaml.Unmarshal(raw, &resource) != nil {
		return Running{}, false
	}
	tags := map[string]string{}
	for documents := yaml.NewDecoder(bytes.NewReader([]byte(resource.Spec))); ; {
		var document struct {
			Kind  string
			Image any
		}
		err := documents.Decode(&document)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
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

// Lines name each node that was not checked, and the nodes that a plan which is not refused moves to the file's version.
func (s Skew) Lines() []string {
	if len(s.Nodes) == 0 {
		return []string{fmt.Sprintf("could not read the Kubernetes version of any node of %s: this plan is not checked against it.", s.Cluster)}
	}
	var lines []string
	for _, n := range s.Silent {
		lines = append(lines, fmt.Sprintf("could not read the Kubernetes version of %s: not checked.", Named(n.Name, n.Address)))
	}
	if moved := s.moved(); len(moved) > 0 && s.Refusal() == nil {
		together := ""
		if slices.ContainsFunc(moved, func(n Running) bool { return n.APIServer != "" }) {
			together = ", all at once: the API may not answer for a few seconds"
		}
		lines = append(lines, fmt.Sprintf("this plan also moves %s from Kubernetes %s to %s%s. `autark8s cluster upgrade %s` does it in order.",
			list(names(moved)), list(versions(moved, s.File)), s.File, together, s.Cluster))
	}
	return lines
}

// Refusal is why the version skew policy does not allow the plan, or nil. With no node answering it is nil.
func (s Skew) Refusal() error {
	var refusals []error
	for _, refusal := range []string{s.refuseChange(), s.refuseNewerKubelet(), s.refuseOlderKubelet(), s.refuseOlderServer(), s.refuseAPIServerSkew()} {
		if refusal != "" {
			refusals = append(refusals, errors.New(refusal))
		}
	}
	return errors.Join(refusals...)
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
	if upgrades {
		// A lost node does not answer, so no upgrade runs until it is made again.
		var servers []string
		for _, n := range s.Nodes {
			if n.APIServer != "" {
				servers = append(servers, n.APIServer)
			}
		}
		way += fmt.Sprintf(" If a node the plan makes was lost, set kubernetes_version back to %s, sync, then set it forward and upgrade.", sorted(servers)[0])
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
	return fmt.Sprintf("`autark8s cluster upgrade` does not go back a minor: set kubernetes_version to %s (the newest the nodes run)%s", newest, then), false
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
