// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"strings"
	"testing"
)

// hostNamed is soundHost with the name and the address, and a libvirt server of its own.
func hostNamed(name, address string) string {
	text := strings.Replace(soundHost, "root@192.0.2.1", "root@"+name, 1)
	text = strings.Replace(text, "192.0.2.1", address, 1)
	return strings.Replace(text, "name: a\n", "name: "+name+"\n", 1)
}

// topologyWarning reads the topology for a command that acts on the hosts, and gives what it warns of and refuses.
func topologyWarning(root string, acted ...string) (warning, refusal string) {
	p := Open(root)
	if _, err := p.Topology(acted, false); err != nil {
		return "", err.Error()
	}
	return p.Elsewhere(), ""
}

func TestAnAddressOfTwoHostsIsRefusedForEitherAndElsewhereAWarning(t *testing.T) {
	root := t.TempDir()
	for name, address := range map[string]string{"a": "192.0.2.1", "b": "192.0.2.1", "c": "192.0.2.3"} {
		writeFile(t, root, "topology/hosts/"+name+".yaml", hostNamed(name, address))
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
		writeFile(t, root, "topology/hosts/"+name+".yaml", hostNamed(name, address))
	}
	twice := cluster("blue") + "  second: {role: worker, nodes: {extra: {ip_last_octet: 10, vcpu: 1, cpu_pool: shared, cpu_shares: 1024, " +
		"memory_mib: 1024, storage_pool: images, system_disk_gib: 10, host: a}}}\n"
	writeFile(t, root, "topology/clusters/blue.yaml", twice)
	const refusal = "topology/clusters/blue.yaml: VMs extra and primary both have ip_last_octet 10"
	const warning = "warning: this command does not use what is wrong in topology/clusters/blue.yaml: run `autark8s check`"
	for acted, want := range map[string][2]string{"a": {"", refusal}, "c": {warning, ""}} {
		if warned, refused := topologyWarning(root, acted); warned != want[0] || refused != want[1] {
			t.Errorf("acting on %s: warned %q and refused %q, want %q and %q", acted, warned, refused, want[0], want[1])
		}
	}
}

func TestAPeersSharedAddressIsRefusedOnlyWhereThePeersAreWritten(t *testing.T) {
	root := t.TempDir()
	for name, address := range map[string]string{"a": "192.0.2.1", "c": "192.0.2.3", "d": "192.0.2.3", "w": "192.0.2.4"} {
		writeFile(t, root, "topology/hosts/"+name+".yaml", hostNamed(name, address))
	}
	node := "vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: images, system_disk_gib: 10"
	blue := strings.Replace(cluster("blue"), "hosts: [a]", "hosts: [a, c, w]", 1) +
		"  others: {role: controlplane, nodes: {second: {host: c, ip_last_octet: 11, " + node + "}}}\n" +
		"  workers: {role: worker, nodes: {third: {host: w, ip_last_octet: 12, " + node + "}}}\n"
	writeFile(t, root, "topology/clusters/blue.yaml", blue)
	writeFile(t, root, "topology/vswitches/v.yaml", "name: v\nvlan: 4000\nsubnets: []\nclusters:\n  blue: { addresses: [] }\n")
	const refusal = "topology/hosts/d.yaml: address 192.0.2.3 is also that of the host c in topology/hosts/c.yaml"
	for _, c := range []struct {
		acted       string
		writesPeers bool
		refused     string
	}{
		{"a", true, refusal},
		{"a", false, ""},
		// A host without a control plane has no peers.
		{"w", true, ""},
	} {
		_, err := Open(root).Topology([]string{c.acted}, c.writesPeers)
		refused := ""
		if err != nil {
			refused = err.Error()
		}
		if refused != c.refused {
			t.Errorf("acting on %s, writing peers %t: refused %q, want %q", c.acted, c.writesPeers, refused, c.refused)
		}
	}
}

func TestAHostAboutToBeReachedIsRefusedForItsSharedAddressAlone(t *testing.T) {
	root := t.TempDir()
	for name, address := range map[string]string{"a": "192.0.2.1", "b": "192.0.2.1", "c": "192.0.2.3"} {
		writeFile(t, root, "topology/hosts/"+name+".yaml", hostNamed(name, address))
	}
	writeFile(t, root, "topology/hosts/broken.yaml", "name: broken\n---\nname: other\n")
	const refusal = "topology/hosts/b.yaml: address 192.0.2.1 is also that of the host a in topology/hosts/a.yaml"
	const warning = "warning: this command does not use what is wrong in topology/hosts/broken.yaml, topology/hosts/b.yaml: run `autark8s check`"
	for name, want := range map[string][2]string{"a": {"", refusal}, "b": {"", refusal}, "c": {warning, ""}} {
		p := Open(root)
		h, err := p.Host(name)
		if err != nil {
			t.Fatal(err)
		}
		warned, refused := "", ""
		if _, err := h.ReadToReach("address"); err != nil {
			refused = err.Error()
		} else {
			warned = p.Elsewhere()
		}
		if warned != want[0] || refused != want[1] {
			t.Errorf("reaching %s: warned %q and refused %q, want %q and %q", name, warned, refused, want[0], want[1])
		}
	}
}

// A copied host file keeps the name and the address of the host it was copied from.
func TestACopiedHostFilesAddressIsComparedUnlessItCannotBeRead(t *testing.T) {
	const refusal = "topology/hosts/b.yaml: address 192.0.2.1 is also that of the host a in topology/hosts/a.yaml"
	const warning = "warning: this command does not use what is wrong in topology/hosts/b.yaml: run `autark8s check`"
	for name, c := range map[string]struct{ other, warned, refused string }{
		"a copy":                 {soundHost, "", refusal},
		"a copy with a new name": {strings.Replace(soundHost, "name: a\n", "name: b\n", 1), "", refusal},
		"two documents":          {soundHost + "---\nname: b\n", warning, ""},
		"not YAML":               {"address: [192.0.2.1\n", warning, ""},
		"an empty file":          {"", warning, ""},
		"no address":             {"name: b\n", warning, ""},
	} {
		root := t.TempDir()
		writeFile(t, root, "topology/hosts/a.yaml", soundHost)
		writeFile(t, root, "topology/hosts/b.yaml", c.other)
		p := Open(root)
		h, err := p.Host("a")
		if err != nil {
			t.Fatal(err)
		}
		warned, refused := "", ""
		if _, err := h.ReadToReach("address"); err != nil {
			refused = err.Error()
		} else {
			warned = p.Elsewhere()
		}
		if warned != c.warned || refused != c.refused {
			t.Errorf("%s: warned %q and refused %q, want %q and %q", name, warned, refused, c.warned, c.refused)
		}
	}
}
