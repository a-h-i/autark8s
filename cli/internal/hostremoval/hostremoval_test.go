// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremoval_test

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/hostremoval"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// stubbedTofu gives the project a tofu that writes to the lock file on init, prints a state with VMs on every host, and
// notes in the project's file `forgotten` what state rm is given.
func stubbedTofu(t *testing.T, p *removalProject) tool.Env {
	t.Helper()
	state := `{"version":4,"resources":[
{"module":"module.host[\"atlas\"]","mode":"managed","type":"libvirt_network","name":"out","instances":[{"attributes":{}}]},
{"module":"module.host[\"atlas\"]","mode":"data","type":"libvirt_node_info","name":"host","instances":[{"attributes":{}}]},
{"module":"module.host[\"atlas\"].module.vm[\"cp-1\"]","mode":"managed","type":"libvirt_volume","name":"system_controlplane","instances":[{"attributes":{}}]},
{"module":"module.host[\"atlas\"].module.vm[\"old\"]","mode":"managed","type":"libvirt_volume","name":"data","instances":[{"index_key":"ssd","attributes":{}}]},
{"module":"module.host[\"atlas\"].module.vm[\"old\"]","mode":"managed","type":"libvirt_volume","name":"config_iso","instances":[{"attributes":{}}]},
{"module":"module.host[\"atlas-2\"].module.vm[\"x\"]","mode":"managed","type":"libvirt_domain","name":"this","instances":[{"attributes":{}}]},
{"module":"module.host[\"borealis\"].module.vm[\"worker-2\"]","mode":"managed","type":"libvirt_domain","name":"this","instances":[{"attributes":{}}]}]}`
	bin := t.TempDir()
	script := "#!/bin/sh\ncd \"${1#-chdir=}\" || exit 1\nshift\ncase \"$1 $2\" in\n\"init \"*) echo new >>.terraform.lock.hcl ;;\n\"state pull\") cat '" + filepath.Join(bin, "state") + "' ;;\n" +
		"\"state rm\") shift 2; echo \"$*\" >>'" + filepath.Join(p.root, "forgotten") + "' ;;\nesac\n"
	for name, text := range map[string]string{"tofu": script, "state": state} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return tool.Plain(p.root).With("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestLookLeavesTheProvidersLockFileAsItWas(t *testing.T) {
	t.Parallel()
	p := newRemovalProject(t)
	env := stubbedTofu(t, p)
	p.write(t, "tofu/clusters/ci/.terraform.lock.hcl", "old\n")
	before := p.files(t)
	if _, err := hostremoval.Look(context.Background(), env, model.Open(p.root), "atlas"); err != nil {
		t.Fatal(err)
	}
	if after := p.files(t); len(after) != len(before) || after["tofu/clusters/ci/.terraform.lock.hcl"] != "old\n" {
		t.Errorf("the lock files changed: %d files, were %d; ci's holds %q", len(after), len(before), after["tofu/clusters/ci/.terraform.lock.hcl"])
	}
}

// The cluster is named as the host, so one file can stand for both. This tofu leaves a file in the project when it runs.
func TestLinkedFilesStopTheRemovalBeforeTofuRuns(t *testing.T) {
	t.Parallel()
	const clusterRel, hostRel, varsRel = "topology/clusters/ci.yaml", "topology/hosts/ci.yaml", "ansible/inventory/host_vars/ci.sops.yaml"
	both := strings.ReplaceAll(ciFile, "atlas", "ci") + "address: 203.0.113.11\n"
	host := removalHostFile("ci", "203.0.113.11", 65536, "vms: { on: a, encrypted: true }")
	for name, c := range map[string]struct {
		files     map[string]string
		link, to  string
		one, same string
	}{
		"the cluster's file is a link to the host's": {map[string]string{hostRel: both}, clusterRel, hostRel, clusterRel, hostRel},
		"the host's file is a link to the cluster's": {map[string]string{clusterRel: both}, hostRel, clusterRel, clusterRel, hostRel},
		"a cluster that no longer names the host": {
			map[string]string{hostRel: strings.NewReplacer("[ci, borealis]", "[borealis]", "host: ci", "host: borealis").Replace(both)}, clusterRel, hostRel, clusterRel, hostRel},
		"the host vars are a link to the cluster's":  {map[string]string{clusterRel: both, hostRel: host}, varsRel, clusterRel, clusterRel, varsRel},
		"the host's file is a link to the host vars": {map[string]string{varsRel: host}, hostRel, varsRel, varsRel, hostRel},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newRemovalProject(t)
			bin := t.TempDir()
			if err := os.WriteFile(filepath.Join(bin, "tofu"), []byte("#!/bin/sh\ntouch '"+filepath.Join(p.root, "ran")+"'\nexit 1\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			env := tool.Plain(p.root).With("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			if c.link == clusterRel {
				if err := os.Remove(filepath.Join(p.root, clusterRel)); err != nil {
					t.Fatal(err)
				}
			}
			for rel, text := range c.files {
				p.write(t, rel, text)
			}
			if err := os.Symlink(filepath.Join(p.root, c.to), filepath.Join(p.root, c.link)); err != nil {
				t.Fatal(err)
			}
			before := p.files(t)
			_, err := hostremoval.Look(context.Background(), env, model.Open(p.root), "ci")
			if want := c.one + " and " + c.same + " are the same file: make them two files, then run the command again; nothing was changed"; err == nil || err.Error() != want {
				t.Errorf("got  %v\nwant %s", err, want)
			}
			if after := p.files(t); !maps.Equal(after, before) {
				t.Error("a file changed, or tofu ran")
			}
		})
	}
}

func TestADiskThatOnlyTheStateHoldsIsLostToo(t *testing.T) {
	t.Parallel()
	p := newRemovalProject(t)
	dropObsByHand(t, p)
	seen, err := hostremoval.Look(context.Background(), stubbedTofu(t, p), model.Open(p.root), "atlas")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := seen.Decide([]hostremoval.Choice{
		{VM: hostremoval.VM{Cluster: "ci", Name: "cp-1"}}, {VM: hostremoval.VM{Cluster: "ci", Name: "worker-1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Clusters) != 2 {
		t.Fatalf("the plan covers %d clusters, want ci and obs", len(plan.Clusters))
	}
	if obs, want := plan.Clusters[1], []string{"cp-1's system disk on atlas", "old's data disk `ssd` on atlas"}; obs.Cluster != "obs" || !slices.Equal(obs.Disks, want) {
		t.Errorf("%s loses %q, want obs and %q", obs.Cluster, obs.Disks, want)
	}
	want := []string{"cp-1's system disk on atlas", "worker-1's system disk on atlas", "worker-1's data disk `ssd` on atlas", "old's data disk `ssd` on atlas"}
	if ci := plan.Clusters[0]; !slices.Equal(ci.Disks, want) || ci.Forgotten != 4 {
		t.Errorf("%d objects and the disks %q, want 4 and %q", ci.Forgotten, ci.Disks, want)
	}
}

// Every set of choices is either refused or carried out as chosen, and leaves every other VM and host as they were.
func TestAPlanDoesWhatWasChosenAndNothingElse(t *testing.T) {
	t.Parallel()
	vms := []hostremoval.VM{{Cluster: "ci", Name: "cp-1"}, {Cluster: "ci", Name: "worker-1"}, {Cluster: "obs", Name: "worker-1"}}
	const undecided = "undecided"
	targets := []string{undecided, "", "atlas", "borealis", "castor", "delos"}
	made := 0
	for n := range len(targets) * len(targets) * len(targets) {
		to := []string{targets[n%6], targets[n/6%6], targets[n/36]}
		var choices []hostremoval.Choice
		may := true
		for i, vm := range vms {
			may = may && to[i] != undecided && to[i] != "atlas" && to[i] != "delos"
			if to[i] != undecided {
				choices = append(choices, hostremoval.Choice{VM: vm, To: to[i]})
			}
		}
		may = may && (to[1] == "" || to[1] != to[2])
		t.Run(fmt.Sprintf("%q", to), func(t *testing.T) {
			p := newRemovalProject(t)
			env := stubbedTofu(t, p)
			seen, err := hostremoval.Look(context.Background(), env, model.Open(p.root), "atlas")
			if err != nil {
				t.Fatal(err)
			}
			plan, err := seen.Decide(choices)
			if (err == nil) != may {
				t.Fatalf("got %v, want a plan: %t", err, may)
			}
			if err != nil {
				return
			}
			made++
			if err := plan.Run(context.Background(), p.root, &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			want := map[string]map[string]string{"ci": {"worker-2": "borealis"}, "obs": {"obs-cp-1": "castor"}}
			for i, vm := range vms {
				if to[i] != "" {
					want[vm.Cluster][vm.Name] = to[i]
				}
			}
			for cluster, nodes := range want {
				c, err := topology.ReadCluster(p.root, cluster)
				if err != nil {
					t.Fatal(err)
				}
				got := map[string]string{}
				for _, n := range c.Nodes {
					got[n.Name] = n.Host
					if !slices.Contains(c.Hosts, n.Host) {
						t.Errorf("%s/%s is on %s, which `hosts` lacks: %v", cluster, n.Name, n.Host, c.Hosts)
					}
				}
				if fmt.Sprint(got) != fmt.Sprint(nodes) || slices.Contains(c.Hosts, "atlas") {
					t.Errorf("%s has %v on %v, want %v and no atlas", cluster, got, c.Hosts, nodes)
				}
			}
			forgotten, _ := os.ReadFile(filepath.Join(p.root, "forgotten"))
			if got := string(forgotten); got != strings.Repeat("-no-color module.host[\"atlas\"]\n", 2) {
				t.Errorf("the states forgot %q", got)
			}
		})
	}
	if made != 21 {
		t.Errorf("%d sets of choices made a plan, want 21", made)
	}
}

func TestAnEditKeepsTheCommentsAndTakesAnEmptyPoolOut(t *testing.T) {
	t.Parallel()
	p := newRemovalProject(t)
	p.mustRemove(t, strings.NewReader(""), append([]string{"--apply"}, everyChoice...)...)
	want := testdata("ci-edited.yaml.txt")
	if got := p.files(t)["topology/clusters/ci.yaml"]; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestAFileThatCantBeEditedStopsTheRemovalBeforeItStarts(t *testing.T) {
	t.Parallel()
	p := newRemovalProject(t)
	// worker-2 takes its values from a VM that is dropped.
	p.replace(t, "topology/clusters/ci.yaml", "cp-1: { host: atlas,", "cp-1: &cp { host: atlas,")
	p.replace(t, "topology/clusters/ci.yaml", "worker-2: { host: borealis, vcpu: 4,", "worker-2: { <<: *cp, host: borealis,")
	_, err := p.changesNothing(t, strings.NewReader(""), "--apply", "--destroy", "ci/cp-1", "--destroy", "ci/worker-1", "--destroy", "obs/worker-1")
	if want := "topology/clusters/ci.yaml can't be edited: take atlas out of it by hand, then run the command again; nothing was changed"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

func TestAVMThatAMergeBringsInStopsTheRemovalBeforeItStarts(t *testing.T) {
	t.Parallel()
	p := newRemovalProject(t)
	const cp = "cp-1: { host: atlas, vcpu: 2, cpu_pool: exclusive, cpu_shares: 1024, memory_mib: 4096, storage_pool: vms, system_disk_gib: 20, ip_last_octet: 10 }"
	p.replace(t, "topology/clusters/ci.yaml", cp, "<<: { "+cp+" }")
	_, err := p.changesNothing(t, strings.NewReader(""), append([]string{"--apply"}, everyChoice...)...)
	if want := "topology/clusters/ci.yaml can't be edited: take atlas out of it by hand, then run the command again; nothing was changed"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

func TestLookRefusesAHostWithoutAFileAndANameThatIsAPath(t *testing.T) {
	t.Parallel()
	p := &removalProject{root: t.TempDir()}
	p.write(t, "topology/hosts/borealis.yaml", "{}\n")
	for host, want := range map[string]string{
		"atlas":          "no host file for atlas: topology/hosts/atlas.yaml",
		"../hosts/atlas": `"../hosts/atlas" is not a host's name: lower-case letters, digits and dashes, starting with a letter`,
	} {
		if _, err := hostremoval.Look(context.Background(), tool.Plain(p.root), model.Open(p.root), host); err == nil || err.Error() != want {
			t.Errorf("got %v, want %s", err, want)
		}
	}
}
