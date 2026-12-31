// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"strings"
	"testing"
)

// topologyWarning reads the topology for a command that acts on the hosts, and gives what it warns of and refuses.
func topologyWarning(root string, acted ...string) (warning, refusal string) {
	p := Open(root)
	if _, err := p.Topology(acted); err != nil {
		return "", err.Error()
	}
	return p.Elsewhere(), ""
}

func TestAnAddressOfTwoHostsIsRefusedForEitherAndElsewhereAWarning(t *testing.T) {
	root := t.TempDir()
	for name, address := range map[string]string{"a": "192.0.2.1", "b": "192.0.2.1", "c": "192.0.2.3"} {
		text := strings.Replace(soundHost, "192.0.2.1", address, 1)
		writeFile(t, root, "topology/hosts/"+name+".yaml", strings.Replace(text, "name: a\n", "name: "+name+"\n", 1))
	}
	const refusal = "topology/hosts/b.yaml: address 192.0.2.1 is also that of the host a in topology/hosts/a.yaml"
	const warning = "warning: this command does not use what is wrong in topology/hosts/b.yaml: run `autark8s check`"
	for acted, want := range map[string][2]string{"a": {"", refusal}, "b": {"", refusal}, "c": {warning, ""}} {
		if warned, refused := topologyWarning(root, acted); warned != want[0] || refused != want[1] {
			t.Errorf("acting on %s: warned %q and refused %q, want %q and %q", acted, warned, refused, want[0], want[1])
		}
	}
}

func TestAnOctetOfTwoVMsIsRefusedForAHostOfTheClusterAndElsewhereAWarning(t *testing.T) {
	root := t.TempDir()
	for name, address := range map[string]string{"a": "192.0.2.1", "c": "192.0.2.3"} {
		text := strings.Replace(soundHost, "192.0.2.1", address, 1)
		writeFile(t, root, "topology/hosts/"+name+".yaml", strings.Replace(text, "name: a\n", "name: "+name+"\n", 1))
	}
	twice := cluster("blue") + "  second: {role: worker, nodes: {extra: {ip_last_octet: 10, vcpu: 1, cpu_pool: shared, cpu_shares: 1024, " +
		"memory_mib: 1024, storage_pool: vms, system_disk_gib: 10, host: a}}}\n"
	writeFile(t, root, "topology/clusters/blue.yaml", twice)
	const refusal = "topology/clusters/blue.yaml: VMs extra and primary both have ip_last_octet 10"
	const warning = "warning: this command does not use what is wrong in topology/clusters/blue.yaml: run `autark8s check`"
	for acted, want := range map[string][2]string{"a": {"", refusal}, "c": {warning, ""}} {
		if warned, refused := topologyWarning(root, acted); warned != want[0] || refused != want[1] {
			t.Errorf("acting on %s: warned %q and refused %q, want %q and %q", acted, warned, refused, want[0], want[1])
		}
	}
}
