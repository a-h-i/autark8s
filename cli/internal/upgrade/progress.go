// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package upgrade

import (
	"regexp"
	"slices"
)

// kubeProxy is the component whose step talosctl starts and never ends.
const kubeProxy = "kube-proxy"

var components = []string{"kube-apiserver", "kube-controller-manager", "kube-scheduler", kubeProxy, "kubelet"}

var (
	headingLine   = regexp.MustCompile(`^updating "?([a-z-]+)"? to version `)
	manifestsLine = regexp.MustCompile(`^updating manifests( \(dry run\))?$`)
	nodeLine      = regexp.MustCompile(`^ ([<>]) "([^"]+)": (.+)$`)
	pullMessage   = regexp.MustCompile(`^pre-pulling (.+)$`)
)

// Kind is what talosctl is busy with.
type Kind int

const (
	Start Kind = iota
	Pull
	Component
	Manifests
)

// Step is what talosctl is busy with: a Pull has an Image and a Node, a Component its name and a Node.
type Step struct {
	Kind                   Kind
	Component, Image, Node string
	// Waiting is the last thing talosctl said of the step.
	Waiting string
}

// Progress is what one run of talosctl has shown.
type Progress struct {
	step      Step
	component string
	known     bool
	done      map[string][]string
}

func newProgress() Progress { return Progress{done: map[string][]string{}} }

// Followed says whether talosctl showed a step of a component that autark8s knows.
func (p Progress) Followed() bool { return p.known }

// Step is the step talosctl was in last.
func (p Progress) Step() Step { return p.step }

// Done are the components that talosctl finished on the node at address, in the order it did; kube-proxy is never among them.
func (p Progress) Done(address string) []string { return p.done[address] }

// Addresses are the nodes that talosctl finished a component on.
func (p Progress) Addresses() []string {
	var all []string
	for address := range p.done {
		all = append(all, address)
	}
	slices.Sort(all)
	return all
}

// read takes one line of talosctl's, and says whether the line starts the limit again.
func (p *Progress) read(line string) bool {
	if m := headingLine.FindStringSubmatch(line); m != nil {
		p.component = m[1]
		return false
	}
	if manifestsLine.MatchString(line) {
		p.step = Step{Kind: Manifests}
		return true
	}
	m := nodeLine.FindStringSubmatch(line)
	if m == nil {
		return false
	}
	node, message := m[2], m[3]
	switch {
	case message == "starting update":
		p.step = Step{Kind: Component, Component: p.component, Node: node}
		p.known = p.known || slices.Contains(components, p.component)
		return true
	case message == "successfully updated":
		if p.component != kubeProxy && !slices.Contains(p.done[node], p.component) {
			p.done[node] = append(p.done[node], p.component)
		}
		p.step.Waiting = message
		return true
	}
	if pull := pullMessage.FindStringSubmatch(message); pull != nil {
		p.step = Step{Kind: Pull, Image: pull[1], Node: node}
		return true
	}
	p.step.Waiting = message
	return false
}
