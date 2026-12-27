// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"encoding/json"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/upgrade"
)

const (
	worker1 = "10.32.7.11"

	// held stands for what a machine config holds beside its images.
	held = "SECRET-CA-KEY"

	bothWays = "`autark8s cluster upgrade ci` to bring the cluster to the file's version, or, where every node runs the same version, set kubernetes_version to it"
)

func refusal(runs, file, gives string) string {
	return "ci runs Kubernetes " + runs + " and its file says " + file + ". This plan would give " + gives + " " + file +
		" at once, outside `autark8s cluster upgrade`. Before you sync, run " + bothWays
}

const gapLine = "ci runs Kubernetes v1.37.3 and its file says v1.37.4, and a sync does not change what it runs. Run " + bothWays

// gapProject is the project ci with a control plane cp-1 and a worker worker-1, whose talosctl answers for each node from
// answers/node-<address> and records in answers/asked each node it was asked.
type gapProject struct{ syncProject }

func newGapProject(t *testing.T, version string) gapProject {
	t.Helper()
	p := gapProject{newSyncProject(t, noDisk)}
	p.topology(t, version, "cp-1", "worker-1")
	if _, err := p.sync(t, noTerminal(), "--files-only"); err != nil {
		t.Fatal(err)
	}
	stubTool(t, "talosctl", `#!/bin/sh
echo talosctl >>`+p.answers+`/calls
case " $* " in
*" get machineconfig v1alpha1 "*)
	echo "$4" >>`+p.answers+`/asked
	[ -e `+p.answers+`/node-$4 ] || { echo "rpc error: connection refused" >&2; exit 1; }
	. `+p.answers+`/node-$4 ;;
*) for last; do :; done; touch "$last" ;;
esac
`)
	return p
}

// topology writes the cluster's file with the control planes and workers named, such as cp-1 and worker-1.
func (p gapProject) topology(t *testing.T, version string, names ...string) {
	t.Helper()
	octets := map[string]string{"cp-1": "10", "cp-2": "12", "worker-1": "11", "worker-2": "14"}
	var cps, workers string
	for _, n := range names {
		line := "      " + n + ": { host: h6, storage_pool: vms, ip_last_octet: " + octets[n] + " }\n"
		if strings.HasPrefix(n, "cp") {
			cps += line
		} else {
			workers += line
		}
	}
	text := "name: ci\nid: 7\napi_hostname: api.ci.infra.example.com\nkubernetes_version: " + version + "\nnode_pools:\n  controlplane:\n    role: controlplane\n    nodes:\n" + cps
	if workers != "" {
		text += "  workers:\n    role: worker\n    nodes:\n" + workers
	}
	p.write(t, "topology/clusters/ci.yaml", text)
}

// machineConfig is what talosctl get prints for a node whose machine config names these versions: the kubelet's, then a
// control plane's API server, controller manager and scheduler.
func machineConfig(versions ...string) string {
	spec := "version: v1alpha1\nmachine:\n  token: " + held + "\n"
	images := []string{"KubeletConfig ghcr.io/siderolabs/kubelet", "KubeAPIServerConfig registry.k8s.io/kube-apiserver",
		"KubeControllerManagerConfig registry.k8s.io/kube-controller-manager", "KubeSchedulerConfig registry.k8s.io/kube-scheduler"}
	for i, v := range versions {
		kind, image, _ := strings.Cut(images[i], " ")
		spec += "---\napiVersion: v1alpha1\nkind: " + kind + "\nimage: " + image + ":" + v + "\n"
	}
	return "node: 10.32.7.10\nmetadata:\n  type: MachineConfigs.config.talos.dev\nspec: |\n  " + strings.ReplaceAll(strings.TrimSuffix(spec, "\n"), "\n", "\n  ") + "\n"
}

func (p gapProject) node(t *testing.T, address, script string) {
	t.Helper()
	p.answer(t, "node-"+address, script)
}

// runs makes the node at address answer with these versions; one version is every component's.
func (p gapProject) runs(t *testing.T, address string, versions ...string) {
	t.Helper()
	if len(versions) == 1 && address != worker1 && address != "10.32.7.14" {
		versions = slices.Repeat(versions, 4)
	}
	p.answer(t, "config-"+address, machineConfig(versions...))
	p.node(t, address, "cat "+p.answers+"/config-"+address+"\n")
}

func (p gapProject) asked(t *testing.T) []string {
	t.Helper()
	asked := strings.Fields(p.stubbed(t, "asked"))
	os.Remove(p.answers + "/asked")
	slices.Sort(asked)
	return asked
}

// machine is a resource change of a plan.
type machine struct {
	typ, node     string
	actions       []string
	unknownConfig bool
}

func bump(node string) machine   { return machine{"talos_machine", node, []string{"update"}, false} }
func change(node string) machine { return machine{"talos_machine", node, []string{"update"}, true} }
func added(node string) machine  { return machine{"talos_machine", node, []string{"create"}, false} }

// plans makes tofu's plan hold these changes.
func (p gapProject) plans(t *testing.T, changes ...machine) {
	t.Helper()
	var resources []map[string]any
	for _, c := range changes {
		address := "module.talos_cluster." + c.typ + ".this"
		var index any
		if c.node != "" {
			index, address = c.node, address+`["`+c.node+`"]`
		}
		unknown := map[string]any{}
		if c.unknownConfig {
			unknown["machine_configuration_hash"] = true
		}
		resources = append(resources, map[string]any{"address": address, "type": c.typ, "name": "this", "index": index,
			"change": map[string]any{"actions": c.actions, "after_unknown": unknown}})
	}
	raw, err := json.Marshal(map[string]any{"format_version": "1.2", "resource_changes": resources})
	if err != nil {
		t.Fatal(err)
	}
	p.answer(t, "plan", "2")
	p.answer(t, "plan.json", string(raw))
}

// open is a project at v1.37.4 whose nodes both run v1.37.3, with a plan of these changes.
func open(t *testing.T, changes ...machine) gapProject {
	t.Helper()
	p := newGapProject(t, "v1.37.4")
	p.runs(t, "10.32.7.10", "v1.37.3")
	p.runs(t, worker1, "v1.37.3")
	p.plans(t, changes...)
	return p
}

// refused runs sync in a terminal that would say yes, a dry run and with --apply, and requires each to fail with want,
// having asked nothing and applied nothing.
func (p gapProject) refused(t *testing.T, want string) string {
	t.Helper()
	var out string
	for how, args := range map[string][]string{"in a terminal": nil, "with --apply": {"--apply"}, "a dry run": {}} {
		var in io.Reader = interact.AsTerminal(strings.NewReader("y\n"))
		if how == "a dry run" {
			in = noTerminal()
		}
		before := p.files(t)
		var err error
		out, err = p.sync(t, in, args...)
		if err == nil || err.Error() != want {
			t.Errorf("%s: got %v\nwant %s", how, err, want)
		}
		if strings.Contains(out, "[y/N]") || strings.Contains(out, "dry run:") {
			t.Errorf("%s: it asked:\n%s", how, out)
		}
		if slices.Contains(p.calls(t), "tofu:apply") || p.files(t) != before {
			t.Errorf("%s: it changed something: %v", how, p.calls(t))
		}
		contains(t, out, "THE PLAN")
	}
	return out
}

// passes runs sync with --apply and requires it to apply the plan.
func (p gapProject) passes(t *testing.T) string {
	t.Helper()
	out, err := p.sync(t, noTerminal(), "--apply")
	if err != nil || !slices.Contains(p.calls(t), "tofu:apply") {
		t.Fatalf("%v, ran %v:\n%s", err, p.calls(t), out)
	}
	return out
}

func silent(t *testing.T, out string) {
	t.Helper()
	if strings.Contains(out, "Kubernetes") {
		t.Errorf("it speaks of the gap:\n%s", out)
	}
}

func TestSyncRefusesAChangedMachineConfigWhileTheGapIsOpen(t *testing.T) {
	want := refusal("v1.37.3", "v1.37.4", "cp-1 and worker-1")
	// A patch, a change of extensions, and a config not known yet all leave the hash unknown.
	p := open(t, change("worker-1"), change("cp-1"))
	p.refused(t, want)
	if got := p.asked(t); !slices.Equal(slices.Compact(got), []string{"10.32.7.10", worker1}) {
		t.Errorf("asked %v", got)
	}
}

func TestSyncRefusesAnAddedNodeWhileTheGapIsOpen(t *testing.T) {
	for name, c := range map[string]struct {
		changes []machine
		gives   string
	}{
		"added":               {[]machine{added("worker-2")}, "worker-2"},
		"added after a bump":  {[]machine{bump("cp-1"), bump("worker-1"), added("worker-2")}, "worker-2"},
		"added and a patch":   {[]machine{change("cp-1"), bump("worker-1"), added("worker-2")}, "cp-1 and worker-2"},
		"a replaced node":     {[]machine{{"talos_machine", "worker-1", []string{"delete", "create"}, false}}, "worker-1"},
		"several of them all": {[]machine{change("cp-1"), change("worker-1"), added("worker-2")}, "cp-1, worker-1 and worker-2"},
	} {
		t.Run(name, func(t *testing.T) {
			p := open(t, c.changes...)
			if strings.Contains(c.gives, "worker-2") {
				p.topology(t, "v1.37.4", "cp-1", "worker-1", "worker-2")
				if _, err := p.sync(t, noTerminal(), "--files-only"); err != nil {
					t.Fatal(err)
				}
			}
			p.refused(t, refusal("v1.37.3", "v1.37.4", c.gives))
			asked := p.asked(t)
			if slices.Contains(asked, "10.32.7.14") {
				t.Error("it asked the node that is not made yet")
			}
			if !slices.Contains(asked, worker1) {
				t.Errorf("it did not ask a node that exists, replaced or not: asked %v", asked)
			}
		})
	}
}

func TestSyncRefusesHalfwayThroughAnUpgradeAndNamesBothVersions(t *testing.T) {
	p := open(t, change("cp-1"))
	p.runs(t, "10.32.7.10", "v1.37.3", "v1.37.4", "v1.37.4", "v1.37.3")
	p.runs(t, worker1, "v1.37.3")
	p.refused(t, refusal("v1.37.3 and v1.37.4", "v1.37.4", "cp-1"))
}

func TestSyncFindsTheGapInEachComponentAlone(t *testing.T) {
	for i, component := range []string{"the kubelet", "the API server", "the controller manager", "the scheduler"} {
		t.Run(component, func(t *testing.T) {
			p := open(t, change("cp-1"))
			versions := slices.Repeat([]string{"v1.37.4"}, 4)
			versions[i] = "v1.37.3"
			p.runs(t, "10.32.7.10", versions...)
			p.runs(t, worker1, "v1.37.4")
			p.refused(t, refusal("v1.37.3 and v1.37.4", "v1.37.4", "cp-1"))
		})
	}
	t.Run("a worker's kubelet", func(t *testing.T) {
		p := open(t, change("cp-1"))
		p.runs(t, "10.32.7.10", "v1.37.4")
		p.refused(t, refusal("v1.37.3 and v1.37.4", "v1.37.4", "cp-1"))
	})
}

func TestSyncRefusalIsTrueWhicheverSideIsNewer(t *testing.T) {
	for name, c := range map[string]struct {
		file, cp, worker, runs string
	}{
		"the file is behind":  {"v1.37.3", "v1.37.4", "v1.37.4", "v1.37.4"},
		"nodes on both sides": {"v1.37.4", "v1.37.5", "v1.37.3", "v1.37.3 and v1.37.5"},
		"three versions":      {"v1.37.10", "v1.37.9", "v1.36.1", "v1.36.1 and v1.37.9"},
	} {
		t.Run(name, func(t *testing.T) {
			for what, change := range map[string]machine{"a patch": change("cp-1"), "a node": added("worker-2")} {
				t.Run(what, func(t *testing.T) {
					p := newGapProject(t, c.file)
					p.runs(t, "10.32.7.10", c.cp)
					p.runs(t, worker1, c.worker)
					p.plans(t, change)
					p.refused(t, refusal(c.runs, c.file, change.node))
				})
			}
		})
	}
}

func TestSyncGoesThroughOnceTheFileIsSetBack(t *testing.T) {
	p := open(t, change("cp-1"), change("worker-1"))
	p.topology(t, "v1.37.3", "cp-1", "worker-1")
	silent(t, p.passes(t))
}

func TestSyncOfTheBumpAloneSaysOnceThatTheUpgradeIsLeft(t *testing.T) {
	for name, c := range map[string]struct {
		in   io.Reader
		args []string
		// after is what the line comes after.
		after string
	}{
		"a dry run": {noTerminal(), nil, "dry run: "},
		"a no":      {interact.AsTerminal(strings.NewReader("n\n")), nil, "[y/N] "},
		"apply":     {noTerminal(), []string{"--apply"}, "THE APPLY"},
		"a yes":     {interact.AsTerminal(strings.NewReader("y\n")), nil, "THE APPLY"},
	} {
		t.Run(name, func(t *testing.T) {
			p := open(t, bump("cp-1"), bump("worker-1"))
			p.answer(t, "apply-says", "THE APPLY")
			out, err := p.sync(t, c.in, c.args...)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(out, gapLine+"\n") != 1 || strings.Index(out, c.after) > strings.Index(out, gapLine) || !strings.Contains(out, c.after) {
				t.Errorf("the line is not there once, after %q:\n%s", c.after, out)
			}
		})
	}
}

func TestSyncDoesNotSayItAfterAFailedApply(t *testing.T) {
	p := open(t, bump("cp-1"))
	p.answer(t, "apply", "1")
	out, err := p.sync(t, noTerminal(), "--apply")
	if err == nil {
		t.Fatal("the apply did not fail")
	}
	silent(t, out)
}

func TestSyncSaysNothingOfTheGapOnceTheNodesRunTheFilesVersion(t *testing.T) {
	p := open(t, bump("cp-1"), bump("worker-1"))
	p.runs(t, "10.32.7.10", "v1.37.4")
	p.runs(t, worker1, "v1.37.4")
	silent(t, p.passes(t))
	if len(p.asked(t)) != 2 {
		t.Error("it did not read both nodes")
	}
}

func TestSyncThatTouchesNoMachineConfigAsksNoNode(t *testing.T) {
	vm := func(actions ...string) machine { return machine{"libvirt_domain", "worker-1", actions, false} }
	for name, changes := range map[string][]machine{
		"a change of a VM":       {vm("update")},
		"a lost node made again": {vm("create"), {"libvirt_volume", "cp-1", []string{"create"}, false}, {"terraform_data", "", []string{"update"}, false}},
		"a node that leaves":     {{"talos_machine", "worker-2", []string{"delete"}, false}, vm("delete")},
		"an untouched machine":   {{"talos_machine", "cp-1", []string{"no-op"}, false}, vm("update")},
	} {
		t.Run(name, func(t *testing.T) {
			p := open(t, changes...)
			silent(t, p.passes(t))
			if got := p.asked(t); len(got) != 0 {
				t.Errorf("asked %v", got)
			}
		})
	}
	t.Run("nothing to do", func(t *testing.T) {
		p := newGapProject(t, "v1.37.4")
		out, err := p.sync(t, noTerminal())
		if err != nil {
			t.Fatal(err)
		}
		silent(t, out)
		contains(t, out, "ci matches its topology: nothing changed")
		if got := p.asked(t); len(got) != 0 {
			t.Errorf("asked %v", got)
		}
	})
}

func TestSyncThatMakesALostNodeAgainWithTheBumpSaysWhatIsLeft(t *testing.T) {
	p := open(t, machine{"libvirt_domain", "cp-1", []string{"create"}, false}, bump("cp-1"), bump("worker-1"))
	contains(t, p.passes(t), gapLine)
}

func TestSyncOfANewClusterAsksNoNode(t *testing.T) {
	cluster := func(actions ...string) machine { return machine{"talos_cluster", "", actions, false} }
	for name, changes := range map[string][]machine{
		"never bootstrapped":           {cluster("create"), added("cp-1"), added("worker-1")},
		"stopped before the bootstrap": {cluster("create"), change("cp-1"), bump("worker-1")},
	} {
		t.Run(name, func(t *testing.T) {
			p := open(t, changes...)
			silent(t, p.passes(t))
			if got := p.asked(t); len(got) != 0 {
				t.Errorf("asked %v", got)
			}
		})
	}
	t.Run("a bootstrap forgotten and created is guarded", func(t *testing.T) {
		p := open(t, cluster("forget", "create"), change("cp-1"))
		p.refused(t, refusal("v1.37.3", "v1.37.4", "cp-1"))
	})
	t.Run("a tainted bootstrap is guarded", func(t *testing.T) {
		p := open(t, cluster("delete", "create"), change("cp-1"))
		p.refused(t, refusal("v1.37.3", "v1.37.4", "cp-1"))
	})
}

func TestSyncReadsNoNodeThatLeftTheFile(t *testing.T) {
	p := open(t, bump("cp-1"), machine{"talos_machine", "worker-2", []string{"delete"}, false})
	contains(t, p.passes(t), gapLine)
	if got := p.asked(t); !slices.Equal(got, []string{"10.32.7.10", worker1}) {
		t.Errorf("asked %v", got)
	}
}

func TestSyncDecidesByTheNodesThatAnswer(t *testing.T) {
	const unread = "could not read the Kubernetes version of worker-1: talosctl: rpc error: connection refused\n"
	for name, c := range map[string]struct {
		change machine
		want   string
	}{
		"beyond the version": {change("cp-1"), refusal("v1.37.3", "v1.37.4", "cp-1")},
		"an added node":      {added("worker-2"), refusal("v1.37.3", "v1.37.4", "worker-2")},
	} {
		t.Run(name, func(t *testing.T) {
			p := open(t, c.change)
			os.Remove(p.answers + "/node-" + worker1)
			contains(t, p.refused(t, c.want), unread)
		})
	}
	t.Run("the bump alone", func(t *testing.T) {
		p := open(t, bump("cp-1"), bump("worker-1"))
		os.Remove(p.answers + "/node-" + worker1)
		contains(t, p.passes(t), unread, gapLine)
	})
	t.Run("all at once", func(t *testing.T) {
		p := open(t, bump("cp-1"))
		// Each node answers only once the other was asked too.
		for node, other := range map[string]string{"10.32.7.10": worker1, worker1: "10.32.7.10"} {
			p.node(t, node, ": >"+p.answers+"/started-"+node+"\nuntil [ -e "+p.answers+"/started-"+other+" ]; do sleep 0.01; done\ncat "+p.answers+"/config-"+node+"\n")
		}
		t.Cleanup(func() { upgrade.AnswerLimit = 20 * time.Second })
		upgrade.AnswerLimit = 5 * time.Second
		out := p.passes(t)
		contains(t, out, gapLine)
		if strings.Contains(out, "could not read") {
			t.Errorf("a node was asked after the other:\n%s", out)
		}
	})
	t.Run("one asked once and in time", func(t *testing.T) {
		p := open(t, bump("cp-1"))
		p.node(t, worker1, "exec sleep 60\n")
		t.Cleanup(func() { upgrade.AnswerLimit = 20 * time.Second })
		upgrade.AnswerLimit = time.Second
		contains(t, p.passes(t), "could not read the Kubernetes version of worker-1: talosctl did not answer in time\n", gapLine)
		if got := p.asked(t); !slices.Equal(got, []string{"10.32.7.10", worker1}) {
			t.Errorf("asked %v", got)
		}
	})
}

// goesOn runs sync with --apply and requires it to apply the plan, having printed the line once and nothing more of the gap.
func (p gapProject) goesOn(t *testing.T, line string) {
	t.Helper()
	out := p.passes(t)
	if strings.Count(out, line) != 1 || !strings.Contains(out, "THE PLAN") {
		t.Errorf("the line is not there once:\n%s\nwant %s", out, line)
	}
	if strings.Contains(out, held) || strings.Contains(out, "Run `autark8s cluster upgrade") || strings.Contains(out, "of worker-1") {
		t.Errorf("more than the line:\n%s", out)
	}
}

func TestSyncWithNoNodeAnsweringGoesOnAndSaysSo(t *testing.T) {
	const start = "could not read which Kubernetes version ci runs: "
	for name, script := range map[string]string{
		"it fails":                   `echo "` + held + `"; echo "rpc error: connection refused" >&2; exit 1`,
		"its answer is not YAML":     `echo '{` + held + `'`,
		"its answer is not a config": `echo '` + held + `'`,
		"its config names no image":  `printf 'spec: |\n  token: ` + held + `\n'`,
		"its config is not YAML":     `printf 'spec: |\n  {` + held + `\n'`,
		"its image is not a string":  `printf 'spec: |\n  kind: KubeletConfig\n  image: [` + held + `]\n'`,
	} {
		t.Run(name, func(t *testing.T) {
			for what, plan := range map[string][]machine{
				"a change and a new node": {change("cp-1"), added("worker-2")},
				"the bump alone":          {bump("cp-1"), bump("worker-1")},
			} {
				t.Run(what, func(t *testing.T) {
					p := open(t, plan...)
					p.node(t, "10.32.7.10", script+"\n")
					p.node(t, worker1, script+"\n")
					p.goesOn(t, start)
				})
			}
		})
	}
}

func TestSyncSaysItReadNoVersionOnceAndBeforeItAsks(t *testing.T) {
	const start = "could not read which Kubernetes version ci runs: "
	for name, c := range map[string]struct {
		in   io.Reader
		args []string
		// apply is tofu apply's exit status, and before is what the line comes before.
		apply, before string
	}{
		"a dry run":       {noTerminal(), nil, "0", "dry run: "},
		"a no":            {interact.AsTerminal(strings.NewReader("n\n")), nil, "0", "[y/N] "},
		"a yes":           {interact.AsTerminal(strings.NewReader("y\n")), nil, "0", "[y/N] "},
		"apply":           {noTerminal(), []string{"--apply"}, "0", "THE APPLY"},
		"an apply failed": {noTerminal(), []string{"--apply"}, "1", "THE APPLY"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newGapProject(t, "v1.37.4")
			p.plans(t, change("cp-1"))
			p.answer(t, "apply", c.apply)
			p.answer(t, "apply-says", "THE APPLY")
			out, err := p.sync(t, c.in, c.args...)
			if (err != nil) != (c.apply == "1") {
				t.Fatal(err)
			}
			if strings.Count(out, start) != 1 || !strings.Contains(out, c.before) || strings.Index(out, start) > strings.Index(out, c.before) {
				t.Errorf("the line is not there once, before %q:\n%s", c.before, out)
			}
		})
	}
}

func TestSyncDecidesByAWorkerThatAnswersAlone(t *testing.T) {
	p := open(t, change("cp-1"), change("worker-1"))
	os.Remove(p.answers + "/node-10.32.7.10")
	out := p.refused(t, refusal("v1.37.3", "v1.37.4", "cp-1 and worker-1"))
	contains(t, out, "could not read the Kubernetes version of cp-1: talosctl: rpc error: connection refused\n")
}

// The plan of a recovery on another host: the control planes' VMs are made and every machine config changes, with nothing to answer.
func TestSyncLetsTheRecoveryOfEveryControlPlaneThrough(t *testing.T) {
	p := newGapProject(t, "v1.37.4")
	p.topology(t, "v1.37.4", "cp-1", "cp-2", "worker-1")
	if _, err := p.sync(t, noTerminal(), "--files-only"); err != nil {
		t.Fatal(err)
	}
	p.plans(t, machine{"libvirt_domain", "cp-1", []string{"create"}, false}, change("cp-1"), change("cp-2"), change("worker-1"))
	p.goesOn(t, "could not read which Kubernetes version ci runs: talosctl: rpc error: connection refused\n")
}

func TestSyncThatMakesEveryControlPlaneSaysWhyItReadNoVersion(t *testing.T) {
	p := open(t, added("cp-1"), change("worker-1"))
	os.Remove(p.answers + "/node-" + worker1)
	p.goesOn(t, "could not read which Kubernetes version ci runs: the plan makes every control plane of the file\n")
}
