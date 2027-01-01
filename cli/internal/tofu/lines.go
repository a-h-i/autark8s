// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/printable"
)

// effect is what a plan does to one resource.
type effect int

const (
	nothing effect = iota
	makes
	changes
	deletes
	replaces
	// other is any actions without a word of their own.
	other
)

func (c Change) effect() effect {
	has := func(action string) bool { return slices.Contains(c.Actions, action) }
	switch {
	case c.Mode != "" && c.Mode != "managed":
		return nothing
	case has("create") && has("delete"):
		return replaces
	case len(c.Actions) != 1:
		return other
	case has("create"):
		return makes
	case has("update"):
		return changes
	case has("delete"):
		return deletes
	case has("no-op"), has("read"):
		return nothing
	}
	return other
}

var (
	vmResource    = regexp.MustCompile(`^module\.host\["([^"]+)"\]\.module\.vm\["([^"]+)"\]\.([a-z_]+\.[a-z_]+)(?:\[.+\])?$`)
	hostResource  = regexp.MustCompile(`^module\.host\["([^"]+)"\]\.([a-z_]+\.[a-z_]+)$`)
	imageResource = regexp.MustCompile(`^module\.cluster\.(talos_image_factory_schematic\.this)$`)
	talosResource = regexp.MustCompile(`(?:^|\.)module\.talos_cluster\.([a-z_]+\.[a-z_]+)(?:\["([^"]+)"\])?$`)
)

// placed is a resource of the platform's modules, by its type and name, with the host and the node it is of, if any.
type placed struct{ resource, host, node string }

// place finds a change's resource in the platform's modules; any other has no resource.
func (c Change) place() placed {
	if m := vmResource.FindStringSubmatch(c.Address); m != nil {
		return placed{m[3], m[1], m[2]}
	}
	if m := hostResource.FindStringSubmatch(c.Address); m != nil {
		return placed{m[2], m[1], ""}
	}
	if m := imageResource.FindStringSubmatch(c.Address); m != nil {
		return placed{m[1], "", ""}
	}
	if m := talosResource.FindStringSubmatch(c.Address); m != nil {
		return placed{m[1], "", m[2]}
	}
	return placed{}
}

// vms is what a plan does to the cluster's VMs, by node, each with its hosts.
type vms struct {
	made, gone, diskMade, diskReplaced map[string][]string
	// known are the nodes that OpenTofu's state has already.
	known map[string]bool
}

// again is whether a VM that is made is of a node the cluster has, which leaves no other host.
func (v vms) again(at placed) bool { return v.known[at.node] && len(v.gone[at.node]) == 0 }

func (p Plan) vms() vms {
	v := vms{map[string][]string{}, map[string][]string{}, map[string][]string{}, map[string][]string{}, map[string]bool{}}
	for _, c := range p.Changes {
		at := c.place()
		switch {
		case at.resource == "libvirt_domain.this" && c.effect() == makes:
			v.made[at.node] = append(v.made[at.node], at.host)
		case at.resource == "libvirt_domain.this" && c.effect() == deletes:
			v.gone[at.node] = append(v.gone[at.node], at.host)
		case strings.HasPrefix(at.resource, "libvirt_volume.system") && c.effect() == makes:
			v.diskMade[at.node] = append(v.diskMade[at.node], at.host)
		case strings.HasPrefix(at.resource, "libvirt_volume.system") && c.effect() == replaces:
			v.diskReplaced[at.node] = append(v.diskReplaced[at.node], at.host)
		case at.resource == "talos_machine.this" && c.effect() != makes:
			v.known[at.node] = true
		}
	}
	return v
}

// summary collects the lines of a plan in the order they are shown.
type summary struct {
	made, changed []string
	// configs and isos are the nodes whose config changes, and those whose config ISO alone is written.
	configs, isos []string
	// installed are the nodes that get another Talos image, and their new config with it.
	installed []string
	// loud are the lines on what starts, restarts or bootstraps, and deleted those on what goes.
	loud, deleted []string
	// unsaid are the addresses of changes that only keep the plan's order.
	unsaid []string
}

// Lines says what a plan that has changes does, the deletes last. A change without words of its own is named by its address, and
// what only keeps an order or saves an output is named where there is nothing else.
func (p Plan) Lines() []string {
	var s summary
	v := p.vms()
	for _, c := range p.Changes {
		if c.PreviousAddress != "" {
			s.changed = append(s.changed, fmt.Sprintf("move %s to %s in OpenTofu's state", printable.Text(c.PreviousAddress), printable.Text(c.Address)))
		}
		if c.Imported {
			s.changed = append(s.changed, fmt.Sprintf("take %s, which exists, into OpenTofu's state", printable.Text(c.Address)))
		}
		if c.effect() != nothing && !s.platform(c, v) {
			s.byAddress(c)
		}
	}
	// A node's new config is written to its config ISO too.
	s.isos = slices.DeleteFunc(s.isos, func(node string) bool { return slices.Contains(s.configs, node) || slices.Contains(s.installed, node) })
	lines := slices.Concat(s.made, s.changed)
	if len(s.configs) > 0 {
		lines = append(lines, "change the config of "+enumerate(s.configs))
	}
	if len(s.isos) > 0 {
		lines = append(lines, "write the config ISO of "+enumerate(s.isos))
	}
	lines = slices.Concat(lines, s.loud, s.deleted)
	if len(lines) > 0 {
		return lines
	}
	for _, address := range s.unsaid {
		lines = append(lines, "change "+address)
	}
	if len(p.Outputs) > 0 {
		lines = append(lines, "save the outputs "+printable.Text(enumerate(p.Outputs)))
	}
	if len(lines) == 0 {
		lines = append(lines, "a change that only OpenTofu's plan shows: see it with --verbose")
	}
	return lines
}

// platform adds the words for a resource of the platform's modules, and says whether it has any.
func (s *summary) platform(c Change, v vms) bool {
	if c.Deposed != "" {
		return false
	}
	at, does := c.place(), c.effect()
	switch at.resource {
	case "libvirt_domain.this":
		return s.domain(c, at, does, v)
	case "libvirt_volume.system", "libvirt_volume.system_controlplane", "libvirt_volume.data", "libvirt_volume.config_iso", "libvirt_volume.talos_iso":
		return s.volume(c, at, does, v)
	case "libvirt_network.out":
		return s.network(at, does)
	case "terraform_data.config_iso":
		switch {
		case (does == makes || does == replaces) && slices.Contains(v.made[at.node], at.host), does == deletes && slices.Contains(v.gone[at.node], at.host):
			return true
		case does == makes, does == replaces:
			s.isos = append(s.isos, at.node)
			return true
		}
	case "talos_image_factory_schematic.this":
		if does == makes || does == changes || does == replaces {
			s.made = append(s.made, "register the Talos image at the Image Factory")
			return true
		}
	case "terraform_data.vms":
		if does == makes || does == changes {
			s.unsaid = append(s.unsaid, printable.Text(c.Address))
			return true
		}
	case "talos_machine.this":
		return s.machine(c, at, does, v)
	case "talos_cluster.this":
		switch {
		case does == makes, does == replaces:
			s.loud = append(s.loud, "BOOTSTRAP the cluster, with a new etcd")
			return true
		case does == changes && c.SameKubernetes:
			s.changed = append(s.changed, "save the cluster's addresses in OpenTofu's state")
			return true
		case does == changes:
			s.loud = append(s.loud, "ANSWER NO: OpenTofu would upgrade Kubernetes itself, which autark8s never means to do")
			return true
		}
	}
	return false
}

func (s *summary) domain(c Change, at placed, does effect, v vms) bool {
	on := at.node + " on " + at.host
	switch does {
	case makes:
		switch {
		case slices.Contains(v.diskMade[at.node], at.host) && v.again(at):
			s.made = append(s.made, "make "+on+" again, with an empty system disk")
		case slices.Contains(v.diskMade[at.node], at.host):
			s.made = append(s.made, "make "+on)
		case slices.Contains(v.diskReplaced[at.node], at.host):
			s.made = append(s.made, fmt.Sprintf("make the VM of %s again", on))
		default:
			s.made = append(s.made, fmt.Sprintf("make the VM of %s again, with the system disk it has", on))
		}
	case changes:
		if c.Starts {
			s.loud = append(s.loud, fmt.Sprintf("START %s, which is not running", on))
		} else {
			s.loud = append(s.loud, fmt.Sprintf("RESTART %s, to change its VM", on))
		}
	case replaces:
		s.loud = append(s.loud, fmt.Sprintf("RESTART %s, to make its VM again", on))
	case deletes:
		s.deleted = append(s.deleted, "DELETE "+on)
	default:
		return false
	}
	return true
}

func (s *summary) volume(c Change, at placed, does effect, v vms) bool {
	d := describe(c.Address, c.Name, c.Index)
	switch {
	case does == makes:
		vm, system := slices.Contains(v.made[at.node], at.host), slices.Contains(v.diskMade[at.node], at.host)
		data := at.resource == "libvirt_volume.data"
		if !vm || data && (!system || v.again(at)) {
			s.made = append(s.made, "make "+d.Name)
		}
	case does == changes:
		s.changed = append(s.changed, "change "+d.Name)
	case does == replaces && d.ISO:
		s.made = append(s.made, "make "+d.Name+" again")
	case does == replaces:
		s.deleted = append(s.deleted, "DELETE "+d.Name+", and make an empty one")
	case does == deletes && d.ISO:
		if !slices.Contains(v.gone[at.node], at.host) {
			s.changed = append(s.changed, "delete "+d.Name)
		}
	case does == deletes:
		s.deleted = append(s.deleted, "DELETE "+d.Name)
	default:
		return false
	}
	return true
}

func (s *summary) network(at placed, does effect) bool {
	name := "the cluster's network on " + at.host
	switch does {
	case makes:
		s.made = append(s.made, "make "+name)
	case changes:
		s.changed = append(s.changed, "change "+name)
	case replaces:
		s.loud = append(s.loud, fmt.Sprintf("CUT OFF the VMs on %s until they restart: %s is made again", at.host, name))
	case deletes:
		s.changed = append(s.changed, "delete "+name)
	default:
		return false
	}
	return true
}

func (s *summary) machine(c Change, at placed, does effect, v vms) bool {
	made, gone := len(v.made[at.node]) > 0, len(v.gone[at.node]) > 0
	switch {
	case (does == makes || does == replaces) && made, does == deletes && gone && !made:
		return true
	case does == makes:
		s.made = append(s.made, "set up Talos on "+at.node)
	case does == changes && c.NewImage:
		s.installed = append(s.installed, at.node)
		s.loud = append(s.loud, fmt.Sprintf("RESTART %s, to install %s", at.node, talosOf(c.Image)))
	case does == changes:
		s.configs = append(s.configs, at.node)
	default:
		return false
	}
	return true
}

// talosOf names the Talos in an installer image, whose tag is its version.
func talosOf(image string) string {
	_, tag, _ := strings.Cut(image[strings.LastIndex(image, "/")+1:], ":")
	if tag == "" {
		return "another Talos image"
	}
	return "the Talos image of " + printable.Text(tag)
}

// byAddress names a change by its address.
func (s *summary) byAddress(c Change) {
	address := printable.Text(c.Address)
	if c.Deposed != "" {
		address += " (what an earlier replacement left)"
	}
	switch c.effect() {
	case makes:
		s.made = append(s.made, "make "+address)
	case changes:
		s.changed = append(s.changed, "change "+address)
	case replaces:
		s.deleted = append(s.deleted, "DELETE "+address+", and make it again")
	case deletes:
		s.deleted = append(s.deleted, "DELETE "+address)
	default:
		s.changed = append(s.changed, printable.Text(strings.Join(c.Actions, " and "))+" "+address)
	}
}

// enumerate names the items in a sentence: "a", "a and b", "a, b and c".
func enumerate(items []string) string {
	last := len(items) - 1
	if last < 1 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:last], ", ") + " and " + items[last]
}
