// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"reflect"
	"testing"
)

const stateOfTwoHosts = `{"version":4,"resources":[
{"module":"module.host[\"atlas\"]","mode":"managed","type":"libvirt_network","name":"out","instances":[{},{}]},
{"module":"module.host[\"atlas\"]","mode":"data","type":"libvirt_node_info","name":"host","instances":[{}]},
{"module":"module.host[\"atlas\"].module.vm[\"cp-1\"]","mode":"managed","type":"libvirt_domain","name":"this","instances":[{}]},
{"module":"module.host[\"atlas\"].module.vm[\"cp-1\"]","mode":"managed","type":"libvirt_volume","name":"system_controlplane","instances":[{}]},
{"module":"module.host[\"atlas\"].module.vm[\"old\"]","mode":"managed","type":"libvirt_volume","name":"data","instances":[{"index_key":"ssd"},{"index_key":"hdd"}]},
{"module":"module.host[\"atlas\"].module.vm[\"old\"]","mode":"managed","type":"libvirt_volume","name":"config_iso","instances":[{"index_key":0}]},
{"module":"module.host[\"atlas-2\"].module.vm[\"x\"]","mode":"managed","type":"libvirt_volume","name":"system","instances":[{}]},
{"mode":"managed","type":"libvirt_network","name":"atlas","instances":[{}]}]}`

// What a state holds on a host is what is forgotten and lost with it.
func TestTheStateOfAHostIsItsModulesAndNoOthers(t *testing.T) {
	for name, c := range map[string]struct {
		state, host string
		want        HostState
	}{
		"its VMs and their disks, no config ISO": {stateOfTwoHosts, "atlas", HostState{Objects: 7, VMs: []string{"cp-1", "old"},
			Disks: []string{SystemDiskName("cp-1", "atlas"), DataDiskName("old", "ssd", "atlas"), DataDiskName("old", "hdd", "atlas")}}},
		"another host's":               {stateOfTwoHosts, "atlas-2", HostState{Objects: 1, VMs: []string{"x"}, Disks: []string{SystemDiskName("x", "atlas-2")}}},
		"nothing on the host":          {stateOfTwoHosts, "castor", HostState{}},
		"nothing at all":               {`{"version":4,"resources":[]}`, "atlas", HostState{Empty: true}},
		"a cluster that was not built": {"", "atlas", HostState{Empty: true}},
	} {
		all, err := parseState([]byte(c.state))
		if err != nil {
			t.Fatal(err)
		}
		if got := onHost(all, c.host); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", name, got, c.want)
		}
	}
}
