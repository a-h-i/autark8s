// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"fmt"
	"reflect"
	"testing"
)

var (
	create  = []string{"create"}
	update  = []string{"update"}
	remove  = []string{"delete"}
	replace = []string{"delete", "create"}
)

// ofVM is a change of a resource of the node's VM on h1.
func ofVM(node, kind, name string, actions []string) Change {
	return Change{Address: fmt.Sprintf("module.host[\"h1\"].module.vm[%q].%s.%s", node, kind, name), Type: kind, Name: name, Actions: actions}
}

func machine(node string, actions []string, configUnknown bool) Change {
	return Change{Address: fmt.Sprintf("module.cluster.talos_machine.this[%q]", node), Type: "talos_machine", Name: "this", Index: node, Actions: actions, ConfigUnknown: configUnknown}
}

func TestMachinesSaysWhichNodesAPlanTouches(t *testing.T) {
	start := ofVM("w-1", "libvirt_domain", "this", update)
	start.Starts = true
	for name, tc := range map[string]struct {
		changes []Change
		want    Machines
	}{
		"nothing": {},
		"a new cluster": {
			[]Change{machine("cp-1", create, false), {Type: "talos_cluster", Name: "this", Actions: create}},
			Machines{NewCluster: true},
		},
		"nodes added": {
			[]Change{
				machine("w-2", create, false), machine("w-1", create, false),
				ofVM("w-1", "libvirt_volume", "system", create), ofVM("w-1", "libvirt_domain", "this", create),
			},
			Machines{Made: []string{"w-1", "w-2"}, Added: []string{"w-1", "w-2"}},
		},
		"system disks made again": {
			[]Change{
				ofVM("w-1", "libvirt_volume", "system", replace), machine("w-1", replace, true),
				ofVM("cp-1", "libvirt_volume", "system_controlplane", replace),
			},
			Machines{Made: []string{"cp-1", "w-1"}},
		},
		"a VM and its disk gone from the host": {
			[]Change{ofVM("w-1", "libvirt_volume", "system", create), ofVM("w-1", "libvirt_domain", "this", create)},
			Machines{Made: []string{"w-1"}, Lost: []string{"w-1"}},
		},
		"a stopped VM starts beside a running VM that restarts": {
			[]Change{start, ofVM("w-2", "libvirt_domain", "this", update)},
			Machines{Lost: []string{"w-1"}},
		},
		"a VM gone, its disk left": {
			[]Change{ofVM("w-1", "libvirt_domain", "this", create)},
			Machines{Lost: []string{"w-1"}},
		},
		"machine configs that differ": {
			[]Change{machine("w-3", replace, false), machine("w-2", update, true), machine("w-1", update, false)},
			Machines{Changed: []string{"w-2", "w-3"}},
		},
		"nothing of a node's version": {
			[]Change{
				ofVM("w-1", "libvirt_volume", "data", create), ofVM("w-2", "libvirt_volume", "system", remove),
				ofVM("w-3", "libvirt_domain", "this", update), machine("w-4", remove, true),
			},
			Machines{},
		},
	} {
		got := Plan{Changes: tc.changes}.Machines()
		for _, names := range []*[]string{&got.Made, &got.Added, &got.Changed, &got.Lost} {
			if len(*names) == 0 {
				*names = nil
			}
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, want %+v", name, got, tc.want)
		}
	}
}

func TestAVolumeOutsideAHostsModuleKeepsItsAddress(t *testing.T) {
	const address = `module.vm["w-1"].libvirt_volume.data["a"]`
	got := Plan{Changes: []Change{{Address: address, Type: "libvirt_volume", Name: "data", Index: "a", Actions: replace}}}.DeletedVolumes()
	if want := []DeletedVolume{{Name: address, Replaced: true}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestAHostsVMIsNamedOnceWhateverItHas(t *testing.T) {
	const module = `module.host["h1"].module.vm["w-1"].`
	got := onHost([]stateResource{
		{address: module + "libvirt_domain.this", managed: true, instances: []string{"x"}},
		{address: module + "libvirt_volume.system", managed: true, instances: []string{"x"}},
		{address: `module.host["h10"].module.vm["w-2"].libvirt_domain.this`, managed: true, instances: []string{"x"}},
	}, "h1")
	if want := (HostState{Objects: 2, VMs: []string{"w-1"}, Disks: []string{"w-1's system disk on h1"}}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
