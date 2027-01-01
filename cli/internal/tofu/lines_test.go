// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// vmChange is a change of a resource of the node's VM on the host, as the platform's modules address it.
func vmChange(host, node, resource string, actions []string) Change {
	return addressed(fmt.Sprintf("module.host[%q].module.vm[%q].%s", host, node, resource), actions)
}

func talosMachine(node string, actions []string) Change {
	return addressed(fmt.Sprintf("module.cluster.module.talos_cluster.talos_machine.this[%q]", node), actions)
}

// addressed is a change of the resource at address, with the type, name and index that the address ends in.
func addressed(address string, actions []string) Change {
	c := Change{Address: address, Actions: actions, Mode: "managed"}
	last := address[strings.LastIndex(address, "].")+1:]
	if at := strings.LastIndex(address, "["); strings.HasSuffix(address, "]") {
		c.Index = strings.Trim(address[at:], `[]"`)
		last = address[:at]
	}
	parts := strings.Split(last, ".")
	c.Type, c.Name = parts[len(parts)-2], parts[len(parts)-1]
	return c
}

var (
	vmsOrder = addressed("module.cluster.module.talos_cluster.terraform_data.vms", update)
	noOp     = []string{"no-op"}
)

// madeNode and goneNode are every change of a node that is added, and of one that is removed.
func madeNode(host, node string) []Change {
	return []Change{
		vmsOrder, talosMachine(node, create), vmChange(host, node, "libvirt_domain.this", create), vmChange(host, node, "libvirt_volume.config_iso", create),
		vmChange(host, node, `libvirt_volume.data["fast"]`, create), vmChange(host, node, "libvirt_volume.system[0]", create), vmChange(host, node, "terraform_data.config_iso", create),
	}
}

func goneNode(host, node string) []Change {
	return []Change{
		vmsOrder, talosMachine(node, remove), vmChange(host, node, "libvirt_domain.this", remove), vmChange(host, node, "libvirt_volume.config_iso", remove),
		vmChange(host, node, `libvirt_volume.data["fast"]`, remove), vmChange(host, node, "libvirt_volume.system[0]", remove), vmChange(host, node, "terraform_data.config_iso", remove),
	}
}

func TestLinesSayWhatAPlanDoes(t *testing.T) {
	installs := func(image string) Change {
		c := talosMachine("w-1", update)
		c.NewImage, c.Image = true, image
		return c
	}
	with := func(c Change, change func(*Change)) Change { change(&c); return c }
	for name, tc := range map[string]struct {
		changes []Change
		want    []string
	}{
		"a node added":   {madeNode("h4", "w-2"), []string{"make w-2 on h4"}},
		"a node removed": {goneNode("h1", "w-1"), []string{"DELETE w-1 on h1", "DELETE w-1's data disk `fast` on h1", "DELETE w-1's system disk on h1"}},
		"a node moved": {
			append(goneNode("h1", "w-1")[2:], slices.Concat(madeNode("h4", "w-1")[2:], []Change{talosMachine("w-1", update)})...),
			[]string{"make w-1 on h4", "change the config of w-1", "DELETE w-1 on h1", "DELETE w-1's data disk `fast` on h1", "DELETE w-1's system disk on h1"},
		},
		"the first node on a host": {
			append(madeNode("h4", "w-2"), addressed(`module.host["h4"].libvirt_network.out`, create), addressed(`module.host["h4"].libvirt_volume.talos_iso`, create)),
			[]string{"make w-2 on h4", "make the cluster's network on h4", "make h4's Talos ISO"},
		},
		"a node whose VM and disks are gone": {
			append(madeNode("h1", "w-1")[2:], talosMachine("w-1", noOp)),
			[]string{"make w-1 on h1 again, with an empty system disk", "make w-1's data disk `fast` on h1"},
		},
		"a VM and a data disk gone, the system disk left": {
			[]Change{vmChange("h1", "w-1", "libvirt_domain.this", create), vmChange("h1", "w-1", `libvirt_volume.data["fast"]`, create)},
			[]string{"make the VM of w-1 on h1 again, with the system disk it has", "make w-1's data disk `fast` on h1"},
		},
		"a VM gone, its system disk replaced": {
			[]Change{vmChange("h1", "w-1", "libvirt_domain.this", create), vmChange("h1", "w-1", "libvirt_volume.system[0]", replace)},
			[]string{"make the VM of w-1 on h1 again", "DELETE w-1's system disk on h1, and make an empty one"},
		},
		"a network replaced under its VMs": {
			[]Change{addressed(`module.host["h1"].libvirt_network.out`, replace), talosMachine("w-1", update)},
			[]string{"change the config of w-1", "CUT OFF the VMs on h1 until they restart: the cluster's network on h1 is made again"},
		},
		"another Talos image registered": {
			[]Change{addressed("module.cluster.talos_image_factory_schematic.this", replace)}, []string{"register the Talos image at the Image Factory"},
		},
		"a VM gone, its disk left": {
			[]Change{vmChange("h1", "w-1", "libvirt_domain.this", create)}, []string{"make the VM of w-1 on h1 again, with the system disk it has"},
		},
		"configs changed, and with them the config ISOs": {
			[]Change{talosMachine("cp-1", update), talosMachine("w-1", update), vmChange("h1", "cp-1", "terraform_data.config_iso", replace), vmChange("h1", "w-1", "terraform_data.config_iso", replace)},
			[]string{"change the config of cp-1 and w-1"},
		},
		"config ISOs alone": {
			[]Change{vmChange("h1", "cp-1", "terraform_data.config_iso", replace), vmChange("h1", "w-1", "terraform_data.config_iso", replace)},
			[]string{"write the config ISO of cp-1 and w-1"},
		},
		"a data disk added": {
			[]Change{vmChange("h1", "w-1", `libvirt_volume.data["fast"]`, create), vmChange("h1", "w-1", "libvirt_domain.this", update), vmChange("h1", "w-1", "terraform_data.config_iso", replace)},
			[]string{"make w-1's data disk `fast` on h1", "write the config ISO of w-1", "RESTART w-1 on h1, to change its VM"},
		},
		"disks replaced": {
			[]Change{vmChange("h1", "w-1", `libvirt_volume.data["fast"]`, replace), vmChange("h1", "cp-1", "libvirt_volume.system_controlplane[0]", []string{"create", "delete"})},
			[]string{"DELETE w-1's data disk `fast` on h1, and make an empty one", "DELETE cp-1's system disk on h1, and make an empty one"},
		},
		"images replaced, which hold no data": {
			[]Change{addressed(`module.host["h4"].libvirt_volume.talos_iso`, replace), vmChange("h1", "w-1", "libvirt_volume.config_iso", replace)},
			[]string{"make h4's Talos ISO again", "make w-1's config ISO on h1 again"},
		},
		"a VM made again": {[]Change{vmChange("h1", "w-1", "libvirt_domain.this", replace)}, []string{"RESTART w-1 on h1, to make its VM again"}},
		"a new Talos": {
			[]Change{installs("factory.talos.dev/metal-installer/abc:v1.15.1"), vmChange("h1", "w-1", "terraform_data.config_iso", replace)},
			[]string{"RESTART w-1, to install the Talos image of v1.15.1"},
		},
		"a Talos image that is not known yet": {[]Change{installs("")}, []string{"RESTART w-1, to install another Talos image"}},
		"a new etcd":                          {[]Change{addressed("module.cluster.module.talos_cluster.talos_cluster.this", replace)}, []string{"BOOTSTRAP the cluster, with a new etcd"}},
		"resources of the project's own": {
			[]Change{addressed("x_y.added", create), addressed("x_y.changed", update), addressed("x_y.gone", remove), addressed(`x_y.again["a"]`, replace), addressed("libvirt_volume.ours", remove),
				addressed("libvirt_domain.this", update), addressed(`module.mine["h1"].talos_machine.this["w-1"]`, update), addressed("module.mine.terraform_data.vms", update)},
			[]string{"make x_y.added", "change x_y.changed", "change libvirt_domain.this", `change module.mine["h1"].talos_machine.this["w-1"]`, "change module.mine.terraform_data.vms",
				"DELETE x_y.gone", `DELETE x_y.again["a"], and make it again`, "DELETE libvirt_volume.ours"},
		},
		"what only the state knows": {
			[]Change{
				with(addressed("x_y.new", noOp), func(c *Change) { c.PreviousAddress = "x_y.old" }),
				with(addressed("x_y.there", noOp), func(c *Change) { c.Imported = true }),
				addressed("x_y.left", []string{"forget"}),
			},
			[]string{"move x_y.old to x_y.new in OpenTofu's state", "take x_y.there, which exists, into OpenTofu's state", "forget x_y.left"},
		},
		"actions sync does not know": {[]Change{addressed("x_y.z", []string{"create", "forget"})}, []string{"create and forget x_y.z"}},
		"what an earlier replacement left": {
			[]Change{with(vmChange("h1", "w-1", "libvirt_domain.this", remove), func(c *Change) { c.Deposed = "a1b2" })},
			[]string{`DELETE module.host["h1"].module.vm["w-1"].libvirt_domain.this (what an earlier replacement left)`},
		},
		"an address that would move the cursor": {[]Change{addressed("x_y.z[\"\x1b[2J\"]", update)}, []string{`change x_y.z["?[2J"]`}},
		"only what keeps an order":              {[]Change{vmsOrder}, []string{"change module.cluster.module.talos_cluster.terraform_data.vms"}},
		"nothing sync can read from it":         {[]Change{addressed("x_y.z", noOp), with(addressed("data.x_y.z", update), func(c *Change) { c.Mode = "data" })}, []string{"a change that only OpenTofu's plan shows: see it with --verbose"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := (Plan{Changes: tc.changes}).Lines(); !slices.Equal(got, tc.want) {
				t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(tc.want, "\n  "))
			}
		})
	}
}

func TestOutputsAreNamedWhereNothingElseChanges(t *testing.T) {
	p := Plan{Outputs: []string{"node_ips", "schematic_id"}}
	if got := p.Lines(); !slices.Equal(got, []string{"save the outputs node_ips and schematic_id"}) {
		t.Errorf("alone: %q", got)
	}
	p.Changes = madeNode("h4", "w-2")
	if got := p.Lines(); !slices.Equal(got, []string{"make w-2 on h4"}) {
		t.Errorf("beside a node: %q", got)
	}
}

// Each resource of the platform's modules by itself, so that none relies on another line to be seen.
func TestNoChangeOfThePlatformsModulesIsHidden(t *testing.T) {
	for _, address := range []string{
		`module.host["h1"].module.vm["w-1"].libvirt_domain.this`, `module.host["h1"].module.vm["w-1"].libvirt_volume.system[0]`,
		`module.host["h1"].module.vm["w-1"].libvirt_volume.system_controlplane[0]`, `module.host["h1"].module.vm["w-1"].libvirt_volume.data["fast"]`,
		`module.host["h1"].module.vm["w-1"].libvirt_volume.config_iso`, `module.host["h1"].module.vm["w-1"].terraform_data.config_iso`,
		`module.host["h1"].libvirt_network.out`, `module.host["h1"].libvirt_volume.talos_iso`, "module.cluster.talos_image_factory_schematic.this",
		"module.cluster.module.talos_cluster.terraform_data.vms", `module.cluster.module.talos_cluster.talos_machine.this["w-1"]`, "module.cluster.module.talos_cluster.talos_cluster.this",
	} {
		for _, actions := range [][]string{create, update, remove, replace, {"create", "delete"}, {"forget"}} {
			lines := Plan{Changes: []Change{addressed(address, actions)}}.Lines()
			if len(lines) != 1 || strings.Contains(lines[0], "--verbose") {
				t.Errorf("%s, %v: %q", address, actions, lines)
			}
			losesData := strings.Contains(address, "libvirt_volume.system") || strings.Contains(address, "libvirt_volume.data")
			if losesData && slices.Contains(actions, "delete") && !strings.HasPrefix(lines[0], "DELETE ") {
				t.Errorf("%s, %v does not say DELETE: %q", address, actions, lines)
			}
		}
	}
}

// What a VM and a talos_cluster get is told from the values in the plan's JSON.
func TestWhatStartsAndWhatUpgradesIsReadFromThePlan(t *testing.T) {
	const vm, cluster = `module.host["h1"].module.vm["w-1"].libvirt_domain.this`, "module.cluster.module.talos_cluster.talos_cluster.this"
	const starts, restarts = "START w-1 on h1, which is not running", "RESTART w-1 on h1, to change its VM"
	const saves, upgrades = "save the cluster's addresses in OpenTofu's state", "ANSWER NO: OpenTofu would upgrade Kubernetes itself, which autark8s never means to do"
	for name, tc := range map[string]struct{ address, before, after, want string }{
		"a VM that is off":                       {vm, `{"running":false,"memory":4}`, `{"running":true,"memory":4}`, starts},
		"a VM that is off, and altered":          {vm, `{"running":false,"memory":4}`, `{"running":true,"memory":8}`, starts},
		"a VM that runs, and is altered":         {vm, `{"running":true,"memory":4}`, `{"running":true,"memory":8}`, restarts},
		"a VM of which it is not known":          {vm, `{"running":null}`, `{"running":true}`, restarts},
		"a VM that is not told to run":           {vm, `{"running":false}`, `{}`, restarts},
		"a cluster with other addresses":         {cluster, `{"node":"a","kubernetes_version":"1.36.8"}`, `{"node":"b","kubernetes_version":"1.36.8"}`, saves},
		"a cluster with another Kubernetes":      {cluster, `{"node":"a","kubernetes_version":"1.36.8"}`, `{"node":"b","kubernetes_version":"1.37.4"}`, upgrades},
		"a cluster whose version is not known":   {cluster, `{"kubernetes_version":"1.36.8"}`, `{}`, upgrades},
		"a cluster whose version was not stated": {cluster, `{}`, `{}`, upgrades},
	} {
		t.Run(name, func(t *testing.T) {
			change := addressed(tc.address, update)
			address, _ := json.Marshal(tc.address)
			got := readPlan(t, fmt.Sprintf(`{"format_version":"1.2","resource_changes":[{"address":%s,"mode":"managed","type":%q,"name":"this","change":{"actions":["update"],"before":%s,"after":%s}}]}`,
				address, change.Type, tc.before, tc.after)).Lines()
			if !slices.Equal(got, []string{tc.want}) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// readPlan is what ReadPlan makes of a plan in JSON.
func readPlan(t *testing.T, plan string) Plan {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{"tofu": "#!/bin/sh\nexec cat " + dir + "/plan.json\n", "plan.json": plan} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Root{env: tool.Plain(dir).With("PATH", dir+":"+os.Getenv("PATH"))}.ReadPlan(t.Context(), "plan")
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// The plan has what OpenTofu 1.13 printed for moved, imported and forgotten resources, and what a new Talos and an output add.
func TestReadPlanKeepsWhatTheLinesNeedAndNoOtherValue(t *testing.T) {
	const plan = `{"format_version":"1.2","resource_changes":[
{"address":"terraform_data.c","previous_address":"terraform_data.a","mode":"managed","type":"terraform_data","name":"c","change":{"actions":["no-op"],"before":{"input":"SECRET"},"after":{"input":"SECRET"}}},
{"address":"terraform_data.e","mode":"managed","type":"terraform_data","name":"e","change":{"actions":["no-op"],"before":{"id":"made-up"},"after":{"id":"made-up"},"importing":{"id":"made-up"}}},
{"address":"terraform_data.b","mode":"managed","type":"terraform_data","name":"b","change":{"actions":["forget"],"before":{"input":"SECRET"},"after":null}},
{"address":"data.x_y.z","mode":"data","type":"x_y","name":"z","change":{"actions":["read"],"before":null,"after":{"image":"SECRET"}}},
{"address":"x_y.z","mode":"managed","type":"x_y","name":"z","change":{"actions":["update"],"before":{"image":"SECRET"},"after":{"image":"SECRET-2"}}},
{"address":"module.cluster.module.talos_cluster.talos_machine.this[\"w-1\"]","mode":"managed","type":"talos_machine","name":"this","index":"w-1","change":{"actions":["update"],"before":{"image":"f.example/i/abc:v1.15.0","machine_configuration":"SECRET"},"after":{"image":"f.example/i/abc:v1.15.1","machine_configuration":"SECRET"}}},
{"address":"module.cluster.module.talos_cluster.talos_machine.this[\"w-2\"]","mode":"managed","type":"talos_machine","name":"this","index":"w-2","change":{"actions":["update"],"before":{"image":"f.example/i/abc:v1.15.0"},"after":{},"after_unknown":{"image":true}}},
{"address":"module.cluster.module.talos_cluster.talos_machine.this[\"w-3\"]","mode":"managed","type":"talos_machine","name":"this","index":"w-3","change":{"actions":["update"],"before":{"image":"f.example/i/abc:v1.15.0"},"after":{"image":"f.example/i/abc:v1.15.0"}}}],
"output_changes":{"y":{"actions":["no-op"],"before":1,"after":1},"x":{"actions":["create"],"before":null,"after":"SECRET"}}}`
	got := readPlan(t, plan)
	want := []string{
		"move terraform_data.a to terraform_data.c in OpenTofu's state", "take terraform_data.e, which exists, into OpenTofu's state", "forget terraform_data.b", "change x_y.z",
		"change the config of w-3", "RESTART w-1, to install the Talos image of v1.15.1", "RESTART w-2, to install another Talos image",
	}
	if lines := got.Lines(); !slices.Equal(lines, want) {
		t.Errorf("got\n  %s\nwant\n  %s", strings.Join(lines, "\n  "), strings.Join(want, "\n  "))
	}
	if !slices.Equal(got.Outputs, []string{"x"}) || strings.Contains(fmt.Sprintf("%+v", got), "SECRET") {
		t.Errorf("it keeps %+v", got)
	}
}
