// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/topology/topologytest"
)

const pinnedNode = "cp-1: { host: h6, storage_pool: vms, ip_last_octet: 10, cpu_pool: exclusive }"

// change replaces a text of a file of the project, which holds it once.
func (p syncProject) change(t *testing.T, rel, was, is string) {
	t.Helper()
	text := p.read(t, rel)
	if strings.Count(text, was) != 1 {
		t.Fatalf("%s does not hold %q once:\n%s", rel, was, text)
	}
	p.write(t, rel, strings.Replace(text, was, is, 1))
}

// secondHost adds the host h5 to the project.
func secondHost(t *testing.T, p syncProject) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "internal", "entail", "testdata", "hosts", "h5.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	p.write(t, "topology/hosts/h5.yaml", string(raw))
}

// Scenarios 1 and 2: check names a fault that only OpenTofu found before, and cluster sync stops on it before it changes anything.
func TestCheckAndSyncRefuseATopologyFault(t *testing.T) {
	const exclusive, shared = "cpus: { exclusive: [], shared: [0, 1] }", "cpus: { exclusive: [0, 1, 2, 3], shared: [4] }"
	for name, c := range map[string]struct {
		change func(t *testing.T, p syncProject)
		fault  string
	}{
		"too many exclusive vCPUs": {
			func(t *testing.T, p syncProject) { p.setNode(t, pinnedNode) },
			"topology/clusters/ci.yaml: 2 exclusive vCPUs on the host h6, which has 0 exclusive cores",
		},
		"an exclusive and shared core": {
			func(t *testing.T, p syncProject) {
				p.change(t, "topology/hosts/h6.yaml", exclusive, "cpus: { exclusive: [1], shared: [0, 1] }")
			},
			"topology/hosts/h6.yaml: cpus.exclusive and cpus.shared both list 1",
		},
		"a disk in a pool the host does not have": {
			func(t *testing.T, p syncProject) {
				p.setNode(t, "cp-1: { host: h6, storage_pool: vms, ip_last_octet: 10, data_disks: { logs: { storage_pool: fast } } }")
			},
			"topology/clusters/ci.yaml: the VM cp-1 has its data disk logs in the storage pool fast, which the host h6 does not have",
		},
		"VMs on two hosts and no vSwitch": {
			func(t *testing.T, p syncProject) {
				secondHost(t, p)
				p.setNode(t, noDisk+"\n      cp-2: { host: h5, storage_pool: vms, ip_last_octet: 11 }")
			},
			"topology/clusters/ci.yaml: VMs on the hosts h5 and h6, and no vSwitch lists the cluster, so they can't reach each other",
		},
		"two hosts with one libvirt_uri": {
			func(t *testing.T, p syncProject) {
				secondHost(t, p)
				p.change(t, "topology/hosts/h5.yaml", "root@203.0.113.5", "root@203.0.113.6")
			},
			"topology/hosts/h6.yaml: libvirt_uri qemu+ssh://root@203.0.113.6/system is also that of the host h5 in topology/hosts/h5.yaml",
		},
		"exclusive VMs of two clusters on one host": {
			func(t *testing.T, p syncProject) {
				p.change(t, "topology/hosts/h6.yaml", exclusive, shared)
				p.setNode(t, pinnedNode)
				other := strings.NewReplacer("name: ci\n", "name: blue\n", "id: 7\n", "id: 8\n", "api.ci.", "api.blue.").Replace(p.read(t, "topology/clusters/ci.yaml"))
				p.write(t, "topology/clusters/blue.yaml", other)
			},
			"topology/hosts/h6.yaml: the clusters blue and ci have exclusive VMs here, which would be pinned to the same cores: set cpu_pool: shared in all but one",
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := newSyncProject(t, noDisk)
			c.change(t, p)
			wantFaults(t, p.root, c.fault)

			before := p.files(t)
			for mode, run := range map[string]struct {
				in   io.Reader
				args []string
			}{
				"a terminal":   {interact.AsTerminal(strings.NewReader("y\n")), nil},
				"--apply":      {noTerminal(), []string{"--apply"}},
				"--files-only": {noTerminal(), []string{"--files-only"}},
				"--check":      {noTerminal(), []string{"--check"}},
			} {
				out, err := p.sync(t, run.in, run.args...)
				if err == nil || err.Error() != c.fault || strings.Contains(out, "[y/N]") || len(p.calls(t)) != 0 {
					t.Errorf("%s: %v, called %v, printed:\n%s\nwant %s", mode, err, p.calls(t), out, c.fault)
				}
			}
			if after := p.files(t); after != before {
				t.Errorf("files changed:\n%s", after)
			}
		})
	}
}

// Scenario 3: a fault on another host does not stop work on a host, which is warned of once.
func TestAFaultOnAnotherHostDoesNotStopAPlay(t *testing.T) {
	root, runs := hostProject(t, "a", "b")
	path := filepath.Join(root, "topology", "hosts", "b.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, strings.Replace(string(raw), "exclusive: [], shared: [0]", "exclusive: [0], shared: [0]", 1))

	out, err := runIn(t, noTerminal(), "--project", root, "host", "configure", "a")

	const warning = "warning: this command does not use what is wrong in topology/hosts/b.yaml: run `autark8s check`"
	if err != nil || strings.Count(out, "warning:") != 1 || !strings.Contains(out, warning) || len(playbookRuns(t, runs)) != 1 {
		t.Fatalf("%v, ran %v, printed:\n%s", err, playbookRuns(t, runs), out)
	}
	out, err = runIn(t, noTerminal(), "--project", root, "host", "configure", "b")
	if want := "inventory: topology/hosts/b.yaml: cpus.exclusive and cpus.shared both list 0"; err == nil || err.Error() != want {
		t.Errorf("on the host itself: %v, want %s, printed:\n%s", err, want, out)
	}
}

// A fault of another cluster does not stop cluster sync, which warns of it once.
func TestSyncWarnsOfAnotherClustersFaultAndGoesOn(t *testing.T) {
	p := newSyncProject(t, noDisk)
	p.setNode(t, pinnedNode)
	p.write(t, "topology/clusters/blue.yaml", strings.NewReplacer("name: ci\n", "name: blue\n", "id: 7\n", "id: 8\n", "api.ci.", "api.blue.").Replace(p.read(t, "topology/clusters/ci.yaml")))
	p.setNode(t, noDisk)
	wantFaults(t, p.root, "topology/clusters/blue.yaml: 2 exclusive vCPUs on the host h6, which has 0 exclusive cores")

	out, err := p.sync(t, noTerminal(), "--files-only")

	const warning = "warning: this command does not use what is wrong in topology/clusters/blue.yaml: run `autark8s check`"
	if err != nil || strings.Count(out, "warning:") != 1 || !strings.Contains(out, warning) {
		t.Errorf("%v, printed:\n%s", err, out)
	}
}

func TestClusterAddRefusesAFaultOfItsOwnVMsAndWritesNothing(t *testing.T) {
	root := clusterProject(t)
	writeFile(t, filepath.Join(root, "topology", "hosts", "host-1.yaml"), topologytest.Host(t, "name: host-1\naddress: 198.51.100.10\ncpus: { exclusive: [1], shared: [0, 1] }\nstorage:\n  volume_groups:\n    vms: { on: a }\n"))
	before := projectTree(t, root)

	_, err := addCI(t, root, noTerminal(), "ci")

	const want = "topology/hosts/host-1.yaml: cpus.exclusive and cpus.shared both list 1"
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
	if !maps.Equal(before, projectTree(t, root)) {
		t.Error("the refused cluster changed the project")
	}
}

// Scenario 4: a cluster on no vSwitch may list two hosts while all its VMs are on one.
func TestAClusterThatMovesBetweenTwoHostsPassesCheck(t *testing.T) {
	p := newSyncProject(t, noDisk)
	secondHost(t, p)
	p.change(t, "topology/clusters/ci.yaml", "hosts: [h6]", "hosts: [h6, h5]")

	wantFaults(t, p.root)
}

// A command that only edits a cluster warns of a fault that cluster sync refuses.
func TestAnEditWarnsOfAFaultSyncRefuses(t *testing.T) {
	p := newSyncProject(t, noDisk)
	p.setNode(t, pinnedNode)

	out, err := runIn(t, noTerminal(), "--project", p.root, "cluster", "signal", "add", "ci", "metrics", "--apply")

	const warning = "warning: this command does not use what is wrong in topology/clusters/ci.yaml: run `autark8s check`"
	if err != nil || strings.Count(out, "warning:") != 1 || !strings.Contains(out, warning) {
		t.Errorf("%v, printed:\n%s", err, out)
	}
}

func TestTakingAClusterOnTwoHostsOffItsVSwitchSaysTheWayOutFirst(t *testing.T) {
	const out = "ci has VMs on two hosts and is on no vSwitch, which `autark8s cluster sync` refuses: first join a vSwitch again (`autark8s vswitch cluster add <vswitch> ci`), or move all its VMs onto one host\n"
	for name, c := range map[string]struct {
		nodes string
		want  bool
	}{
		"two hosts": {noDisk + "\n      cp-2: { host: h5, storage_pool: vms, ip_last_octet: 11 }", true},
		"one host":  {noDisk, false},
	} {
		t.Run(name, func(t *testing.T) {
			p := newSyncProject(t, noDisk)
			secondHost(t, p)
			p.setNode(t, c.nodes)
			p.write(t, "topology/vswitches/v.yaml", "name: v\nvlan: 4000\nsubnets: [{ ip: 198.51.100.0, mask: 29, gateway: 198.51.100.1 }]\nclusters:\n  ci: { addresses: [{ ip: 198.51.100.2, prefix: 32 }] }\n")

			printed, err := runIn(t, noTerminal(), "--project", p.root, "vswitch", "cluster", "remove", "v", "ci")

			next := strings.Index(printed, "cluster sync ci --files-only")
			if err != nil || next < 0 || strings.Contains(printed, out) != c.want || (c.want && strings.Index(printed, out) > next) {
				t.Errorf("%v, printed:\n%s", err, printed)
			}
		})
	}
}
