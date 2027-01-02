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
	"github.com/a-h-i/autark8s/cli/internal/clusterhealth"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/topology/topologytest"
	"github.com/a-h-i/autark8s/cli/internal/upgrade"
)

const (
	cp1, cp2, cp3    = "small-cp-1", "small-cp-2", "small-cp-3"
	wk1, wk2         = "small-worker-1", "small-worker-2"
	wk1Address       = "10.32.1.11"
	held             = "SECRET-CA-KEY"
	everyNode        = "small-cp-1, small-cp-2, small-cp-3 and small-worker-1"
	everyCP          = "small-cp-1, small-cp-2 and small-cp-3"
	anyNodeUnread    = "could not read the Kubernetes version of any node of ci: this plan is not checked against it."
	worker1Unread    = "could not read the Kubernetes version of small-worker-1 (10.32.1.11): not checked."
	notAMinorNewer   = "A kubelet must not be a minor newer than an API server."
	notThreeOlder    = "A kubelet must not be more than three minors older than an API server."
	movesAllFromSame = "this plan also moves " + everyNode + " from Kubernetes v1.37.3 to v1.37.4, all at once: the API may not answer for a few seconds. `autark8s cluster upgrade ci` does it in order."
)

var addresses = map[string]string{cp1: "10.32.1.10", cp2: "10.32.1.12", cp3: "10.32.1.13", wk1: wk1Address, wk2: "10.32.1.14"}

func changeRefused(runs, file, gives, way string) string {
	return "ci runs Kubernetes " + runs + " and its file says " + file + ", another minor. This plan would give " + gives + " " + file +
		" at once and in no order. " + way
}

// ifLost is the way on for a lost node, naming the oldest API server's version.
func ifLost(version string) string {
	return " If a node the plan makes was lost, set kubernetes_version back to " + version + ", sync, then set it forward and upgrade."
}

func joinRefused(made, file, servers, verb, versions, rule, way string) string {
	return made + " would join on Kubernetes " + file + " while " + servers + " " + verb + " the API server of " + versions + ". " + rule + " " + way
}

func backTo(version string) string {
	return "`autark8s cluster upgrade` does not go back a minor: set kubernetes_version to " + version + " (the newest the nodes run), then sync again."
}

// skewProject is ci with three control planes and a worker. Its talosctl answers from answers/node-<address>, and runs
// upgradeProject's scripts for everything an upgrade asks of it.
type skewProject struct{ syncProject }

func newSkewProject(t *testing.T, version string) skewProject {
	t.Helper()
	p := skewProject{newSyncProject(t, noDisk)}
	p.topology(t, version, cp1, cp2, cp3, wk1)
	u := p.cluster()
	u.serve(t)
	p.members(t, cp1, cp2, cp3)
	u.replay(t, "dry", "dry-run")
	u.replay(t, "upgrade", "upgrade")
	t.Cleanup(func() { upgrade.Limit, clusterhealth.AnswerLimit = 10*time.Minute, 20*time.Second })
	stubTool(t, "talosctl", `#!/bin/sh
echo talosctl >>`+p.answers+`/calls
case " $* " in
*" get machineconfig v1alpha1 "*)
	echo "$4" >>`+p.answers+`/asked
	[ -e `+p.answers+`/node-$4 ] || { echo "rpc error: connection refused" >&2; exit 1; }
	. `+p.answers+`/node-$4 ;;
*" etcd status "*)
	[ -s `+p.answers+`/status-$4 ] || { echo "status unavailable" >&2; exit 1; }
	cat `+p.answers+`/status-$4 ;;
*" etcd members "*)
	case "$(cat `+p.answers+`/status-$4)" in
	*0000000000000000*)
		echo "NODE   ID   HOSTNAME   PEER URLS   CLIENT URLS   LEARNER"
		echo "error from node $4: rpc error: code = Unknown desc = etcdserver: no leader" >&2
		exit 1 ;;
	""|*"   true "*) echo "member list unavailable" >&2; exit 1 ;;
	esac
	cat `+p.answers+`/members-$4 ;;
*" get services "*) . `+p.answers+`/services-$4 ;;
*" kubeconfig "*) . `+p.answers+`/kubeconfig ;;
*" upgrade-k8s "*)
	echo $$ >`+p.answers+`/pid
	case " $* " in
	*" --dry-run "*) echo upgrade:dry >>`+p.answers+`/calls; . `+p.answers+`/dry ;;
	*) echo upgrade:run >>`+p.answers+`/calls; . `+p.answers+`/upgrade ;;
	esac ;;
*) for last; do :; done; touch "$last" ;;
esac
`)
	stubTool(t, "kubectl", `#!/bin/sh
case " $* " in *" get nodes "*) . `+p.answers+`/nodes; exit ;; esac
echo kubectl >>`+p.answers+`/calls
case "$*" in *" crd "*) cat `+p.answers+`/crd 2>/dev/null || true ;; *) cat `+p.answers+`/volumes ;; esac
`)
	return p
}

// cluster scripts the upgrade's dry run, upgrade, etcd and node answers.
func (p skewProject) cluster() upgradeProject { return upgradeProject{p.root, p.answers} }

// topology writes the cluster's file with the nodes named, and the files that follow from it.
func (p skewProject) topology(t *testing.T, version string, names ...string) {
	t.Helper()
	var cps, workers string
	for _, n := range names {
		line := "      " + n + ": { host: h6, storage_pool: vms, ip_last_octet: " + strings.TrimPrefix(addresses[n], "10.32.1.") + " }\n"
		if strings.Contains(n, "-cp-") {
			cps += line
		} else {
			workers += line
		}
	}
	p.write(t, "topology/clusters/ci.yaml", topologytest.Cluster(t, "name: ci\nid: 1\napi_hostname: api.ci.infra.example.com\nkubernetes_version: "+version+
		"\nnode_pools:\n  controlplane:\n    role: controlplane\n    nodes:\n"+cps+"  workers:\n    role: worker\n    nodes:\n"+workers))
	if _, err := p.sync(t, noTerminal(), "--files-only"); err != nil {
		t.Fatal(err)
	}
}

// config is talosctl get's output for these versions: kubelet, API server, controller manager, scheduler.
func config(versions ...string) string {
	spec := "version: v1alpha1\nmachine:\n  token: " + held + "\n"
	images := []string{"KubeletConfig ghcr.io/siderolabs/kubelet", "KubeAPIServerConfig registry.k8s.io/kube-apiserver",
		"KubeControllerManagerConfig registry.k8s.io/kube-controller-manager", "KubeSchedulerConfig registry.k8s.io/kube-scheduler"}
	for i, v := range versions {
		kind, image, _ := strings.Cut(images[i], " ")
		spec += "---\napiVersion: v1alpha1\nkind: " + kind + "\nimage: " + image + ":" + v + "\n"
	}
	return "node: 10.32.1.10\nmetadata:\n  type: MachineConfigs.config.talos.dev\nspec: |\n  " + strings.ReplaceAll(strings.TrimSuffix(spec, "\n"), "\n", "\n  ") + "\n"
}

func (p skewProject) script(t *testing.T, node, script string) {
	t.Helper()
	p.answer(t, "node-"+addresses[node], script)
}

// runs makes the nodes answer with these versions; one version is every component's.
func (p skewProject) runs(t *testing.T, version string, nodes ...string) {
	t.Helper()
	for _, n := range nodes {
		versions := []string{version}
		if strings.Contains(n, "-cp-") {
			versions = slices.Repeat(versions, 4)
		}
		p.components(t, n, versions...)
	}
}

func (p skewProject) components(t *testing.T, node string, versions ...string) {
	t.Helper()
	p.answer(t, "config-"+addresses[node], config(versions...))
	p.script(t, node, "cat "+p.answers+"/config-"+addresses[node]+"\n")
}

func (p skewProject) silence(node string) { os.Remove(p.answers + "/node-" + addresses[node]) }

func (p skewProject) asked(t *testing.T) []string {
	t.Helper()
	asked := strings.Fields(p.stubbed(t, "asked"))
	os.Remove(p.answers + "/asked")
	slices.Sort(asked)
	return asked
}

// planned is one resource change of a plan.
type planned struct {
	address, typ, name string
	index              any
	actions            []string
	unknownConfig      bool
	starts             bool
}

func machineChange(node string, unknown bool, actions ...string) planned {
	return planned{address: `module.talos_cluster.talos_machine.this["` + node + `"]`, typ: "talos_machine", name: "this", index: node, actions: actions, unknownConfig: unknown}
}

// bumped is a talos_machine that a change of the version alone updates, patched one whose config differs beyond it.
func bumped(node string) planned  { return machineChange(node, false, "update") }
func patched(node string) planned { return machineChange(node, true, "update") }

func vmChange(node string, actions ...string) planned {
	return planned{address: `module.host["h6"].module.vm["` + node + `"].libvirt_domain.this`, typ: "libvirt_domain", name: "this", actions: actions}
}

func startVM(node string) planned {
	change := vmChange(node, "update")
	change.starts = true
	return change
}

func volumeMade(node string, actions ...string) planned {
	name := "system"
	if strings.Contains(node, "-cp-") {
		name = "system_controlplane"
	}
	return planned{address: `module.host["h6"].module.vm["` + node + `"].libvirt_volume.` + name + `[0]`, typ: "libvirt_volume", name: name, index: 0, actions: actions}
}

// added is a node new to the file, and remade one whose VM is gone, with its disk.
func added(node string) []planned {
	return []planned{machineChange(node, false, "create"), volumeMade(node, "create")}
}
func remade(node string) []planned {
	return []planned{bumped(node), volumeMade(node, "create")}
}

func patchedAll() []planned { return []planned{patched(cp1), patched(cp2), patched(cp3), patched(wk1)} }

func (p skewProject) plans(t *testing.T, changes ...planned) {
	t.Helper()
	var resources []map[string]any
	for _, c := range changes {
		unknown := map[string]any{}
		if c.unknownConfig {
			unknown["machine_configuration_hash"] = true
		}
		change := map[string]any{"actions": c.actions, "after_unknown": unknown}
		if c.typ == "libvirt_domain" && slices.Equal(c.actions, []string{"update"}) {
			change["before"] = map[string]bool{"running": !c.starts}
			change["after"] = map[string]bool{"running": true}
		}
		resources = append(resources, map[string]any{"address": c.address, "type": c.typ, "name": c.name, "index": c.index, "change": change})
	}
	raw, err := json.Marshal(map[string]any{"format_version": "1.2", "resource_changes": resources})
	if err != nil {
		t.Fatal(err)
	}
	p.answer(t, "plan", "2")
	p.answer(t, "plan.json", string(raw))
}

// on is a project whose file says file and whose four nodes run version.
func on(t *testing.T, file, version string, changes ...planned) skewProject {
	t.Helper()
	p := newSkewProject(t, file)
	p.runs(t, version, cp1, cp2, cp3, wk1)
	p.plans(t, changes...)
	return p
}

// refused requires sync to fail with want every way it is run, having asked and applied nothing.
func (p skewProject) refused(t *testing.T, want string) string {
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
		if strings.Contains(out, "[y/N]") || strings.Contains(out, "dry run:") || strings.Contains(out, "also moves") {
			t.Errorf("%s: it went on:\n%s", how, out)
		}
		if slices.Contains(p.calls(t), "tofu:apply") || p.files(t) != before {
			t.Errorf("%s: it changed something: %v", how, p.calls(t))
		}
		contains(t, out, "waiting for OpenTofu's plan of ci\n")
		if strings.Contains(out, afterAFailure) {
			t.Errorf("%s: it lists what it would do:\n%s", how, out)
		}
	}
	return out
}

// passes runs sync with --apply and requires it to apply the plan without a word of versions beyond want.
func (p skewProject) passes(t *testing.T, want ...string) string {
	t.Helper()
	out, err := p.sync(t, noTerminal(), "--apply")
	if err != nil || !slices.Contains(p.calls(t), "tofu:apply") {
		t.Fatalf("%v, ran %v:\n%s", err, p.calls(t), out)
	}
	if strings.Count(out, "Kubernetes") != len(want) || strings.Contains(out, held) {
		t.Errorf("it says %d things of versions, want %d:\n%s", strings.Count(out, "Kubernetes"), len(want), out)
	}
	contains(t, out, want...)
	return out
}

func TestSyncSaysWhichNodesAConfigChangeMovesWithinAMinor(t *testing.T) {
	p := on(t, "v1.37.4", "v1.37.3", patchedAll()...)
	p.passes(t, movesAllFromSame)

	for name, c := range map[string]struct {
		in    io.Reader
		apply bool
	}{"a no": {interact.AsTerminal(strings.NewReader("n\n")), false}, "a dry run": {noTerminal(), false}, "a yes": {interact.AsTerminal(strings.NewReader("y\n")), true}} {
		before := p.files(t)
		out, err := p.sync(t, c.in)
		if err != nil || slices.Contains(p.calls(t), "tofu:apply") != c.apply || !c.apply && p.files(t) != before {
			t.Errorf("%s: %v, ran %v", name, err, p.calls(t))
		}
		question := "[y/N]"
		if name == "a dry run" {
			question = "dry run:"
		}
		if strings.Count(out, movesAllFromSame+"\n") != 1 || strings.Index(out, movesAllFromSame) > strings.Index(out, question) {
			t.Errorf("%s: the line is not there once, before the question:\n%s", name, out)
		}
	}
}

func TestSyncPrintsWhatItReadOfVersionsOnStandardError(t *testing.T) {
	p := on(t, "v1.37.4", "v1.37.3", patched(cp1))
	p.silence(wk1)
	var out, errOut strings.Builder
	cmd := NewWith("test", func(string) release.Verifier { return fakeVerifier{} })
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetIn(noTerminal())
	cmd.SetArgs([]string{"--project", p.root, "cluster", "sync", "ci"})
	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	contains(t, errOut.String(), "this plan also moves small-cp-1", worker1Unread)
	if strings.Contains(out.String(), "Kubernetes") {
		t.Errorf("standard output holds it:\n%s", out.String())
	}
}

// notBrought is the line for the nodes a plan leaves behind the file's version.
func notBrought(nodes, version string) string {
	return "this plan does not bring " + nodes + " to Kubernetes " + version + ": run `autark8s cluster upgrade ci` after it"
}

func TestSyncNamesTheNodesThePlanChangesAndThoseItLeaves(t *testing.T) {
	p := on(t, "v1.37.4", "v1.37.3", bumped(cp1), bumped(cp2), bumped(cp3), patched(wk1))
	p.passes(t, "this plan also moves small-worker-1 from Kubernetes v1.37.3 to v1.37.4. `autark8s cluster upgrade ci` does it in order.",
		notBrought(everyCP, "v1.37.4"))
}

func TestSyncNamesEachVersionANodeMovesFrom(t *testing.T) {
	p := on(t, "v1.37.4", "v1.37.4", patchedAll()...)
	p.runs(t, "v1.37.2", cp1)
	p.runs(t, "v1.37.3", wk1)
	p.passes(t, "this plan also moves small-cp-1 and small-worker-1 from Kubernetes v1.37.2 and v1.37.3 to v1.37.4,")
}

func TestSyncAddsANodeWithinAMinorWithoutAnUpgrade(t *testing.T) {
	p := on(t, "v1.37.4", "v1.37.3", append(added(wk2), bumped(cp1))...)
	p.topology(t, "v1.37.4", cp1, cp2, cp3, wk1, wk2)
	out, err := p.sync(t, interact.AsTerminal(strings.NewReader("y\n")))
	if calls := p.calls(t); err != nil || !slices.Contains(calls, "tofu:apply") || slices.Contains(calls, "upgrade:dry") {
		t.Errorf("%v, ran %v:\n%s", err, calls, out)
	}
	contains(t, out, "[y/N]", notBrought(everyNode, "v1.37.4"))
	if got := p.asked(t); slices.Contains(got, addresses[wk2]) || len(got) != 4 {
		t.Errorf("asked %v", got)
	}
}

// upgrades runs sync with --apply and requires the dry run, the upgrade and then the plan, in that order.
func (p skewProject) upgrades(t *testing.T, want ...string) string {
	t.Helper()
	out, err := p.sync(t, noTerminal(), "--apply")
	calls := p.calls(t)
	dry, run, apply := slices.Index(calls, "upgrade:dry"), slices.Index(calls, "upgrade:run"), slices.Index(calls, "tofu:apply")
	if err != nil || dry < 0 || run < dry || apply < run {
		t.Fatalf("%v, ran %v:\n%s", err, calls, out)
	}
	if strings.Contains(out, "also moves") || strings.Contains(out, "does not bring") || strings.Contains(out, held) {
		t.Errorf("it words the plan's versions beside the upgrade:\n%s", out)
	}
	contains(t, out, want...)
	return out
}

func TestSyncFindsAnotherMinorInEachComponentAlone(t *testing.T) {
	for i, component := range []string{"the kubelet", "the API server", "the controller manager", "the scheduler"} {
		t.Run(component, func(t *testing.T) {
			p := on(t, "v1.37.4", "v1.37.4", patched(cp1))
			versions := slices.Repeat([]string{"v1.37.4"}, 4)
			versions[i] = "v1.36.8"
			p.components(t, cp1, versions...)
			p.upgrades(t, " 1. Kubernetes v1.36.8 -> v1.37.4, one component and one node at a time\n")
		})
	}
}

func TestSyncUpgradesAheadOfAReplacedMachineOfARunningNodeAcrossAMinor(t *testing.T) {
	p := on(t, "v1.37.4", "v1.36.8", machineChange(wk1, false, "delete", "create"))
	p.upgrades(t)
}

func TestSyncUpgradesWhileANodeThePlanLeavesIsAMinorBehind(t *testing.T) {
	p := on(t, "v1.37.4", "v1.36.8", patched(cp1))
	p.runs(t, "v1.37.3", cp1)
	p.upgrades(t, " 1. Kubernetes v1.36.8 and v1.37.3 -> v1.37.4, one component and one node at a time\n")
}

func TestSyncUpgradesBeforeAnAddedNodeJoins(t *testing.T) {
	p := on(t, "v1.37.4", "v1.36.8", added(wk2)...)
	p.topology(t, "v1.37.4", cp1, cp2, cp3, wk1, wk2)
	p.upgrades(t, " 1. Kubernetes v1.36.8 -> v1.37.4, one component and one node at a time\n")
	if got := p.asked(t); slices.Contains(got, addresses[wk2]) {
		t.Errorf("it asked the node that is not made yet: %v", got)
	}
}

func TestSyncUpgradesBeforeAMadeNodeWithOneAPIServerStillBehind(t *testing.T) {
	p := on(t, "v1.37.4", "v1.37.4", added(wk2)...)
	p.topology(t, "v1.37.4", cp1, cp2, cp3, wk1, wk2)
	p.components(t, cp2, "v1.36.8", "v1.36.7", "v1.36.8", "v1.36.8")
	p.upgrades(t, " 1. Kubernetes v1.36.7 and v1.36.8 -> v1.37.4, one component and one node at a time\n")
}

// without is the way on a refusal names where no upgrade can run.
func without(what, version string) string {
	return "No upgrade runs without " + what + ": set kubernetes_version back to " + version + ", sync, then set it forward and sync again."
}

func TestSyncRefusesALostNodeMadeAgainWhileAnAPIServerIsAMinorBehind(t *testing.T) {
	p := on(t, "v1.37.4", "v1.36.8", remade(wk1)...)
	p.silence(wk1)
	p.refused(t, joinRefused(wk1, "v1.37.4", everyCP, "run", "v1.36.8", notAMinorNewer, without(wk1, "v1.36.8")))
	if got := p.asked(t); slices.Contains(got, wk1Address) {
		t.Errorf("it asked the node that is made again: %v", got)
	}
}

// halfway is an upgrade stopped after the control planes: their components are on the file's version, the kubelets not.
func halfway(t *testing.T, changes ...planned) skewProject {
	t.Helper()
	p := on(t, "v1.37.4", "v1.36.8", changes...)
	for _, n := range []string{cp1, cp2, cp3} {
		p.components(t, n, "v1.36.8", "v1.37.4", "v1.37.4", "v1.37.4")
	}
	return p
}

func TestSyncLetsALostNodeThroughOnceEveryAPIServerIsOnTheMinor(t *testing.T) {
	p := halfway(t, remade(cp3)...)
	p.silence(cp3)
	out := p.passes(t, "this sync brings back small-cp-3 first. To upgrade small-cp-1, small-cp-2 and small-worker-1 to Kubernetes v1.37.4, run `autark8s cluster sync ci` again once all nodes are ready.")
	if strings.Contains(out, "one component and one node at a time") || slices.Contains(p.calls(t), "upgrade:dry") {
		t.Errorf("it upgraded:\n%s", out)
	}
}

func TestSyncFinishesAStoppedUpgradeBeforeAnAddedNode(t *testing.T) {
	p := halfway(t, added(wk2)...)
	p.topology(t, "v1.37.4", cp1, cp2, cp3, wk1, wk2)
	p.upgrades(t, " 1. Kubernetes v1.36.8 -> v1.37.4, one component and one node at a time\n")
}

func TestSyncFinishesAStoppedUpgradeBeforeAConfigChange(t *testing.T) {
	p := halfway(t, patchedAll()...)
	p.upgrades(t, " 1. Kubernetes v1.36.8 -> v1.37.4, one component and one node at a time\n")
}

func TestSyncOfMixedMinorsWithTheFileBehindHasTheUpgradeRunBeforeTheSync(t *testing.T) {
	p := halfway(t, patchedAll()...)
	p.topology(t, "v1.36.8", cp1, cp2, cp3, wk1)
	p.refused(t, changeRefused("v1.36.8 and v1.37.4", "v1.36.8", everyCP,
		"`autark8s cluster upgrade` does not go back a minor: set kubernetes_version to v1.37.4 (the newest the nodes run), run `autark8s cluster upgrade ci`, then sync again."))
}

func TestSyncRefusesAConfigChangeWithTheFileAMinorBehind(t *testing.T) {
	p := on(t, "v1.36.8", "v1.37.4", patchedAll()...)
	p.refused(t, changeRefused("v1.37.4", "v1.36.8", everyNode, backTo("v1.37.4")))
}

func skip(minor string) string {
	return "`autark8s cluster upgrade` skips no minor: set kubernetes_version to a version of " + minor + ", run `autark8s cluster sync ci`, and go on from there."
}

func TestSyncNamesTheNextMinorWhereTheFileIsTwoAhead(t *testing.T) {
	p := on(t, "v1.38.1", "v1.36.8", patched(cp1))
	p.refused(t, changeRefused("v1.36.8", "v1.38.1", cp1, skip("v1.37")))
	p.plans(t, added(wk2)...)
	p.topology(t, "v1.38.1", cp1, cp2, cp3, wk1, wk2)
	p.refused(t, joinRefused(wk2, "v1.38.1", everyCP, "run", "v1.36.8", notAMinorNewer, skip("v1.37")+ifLost("v1.36.8")))

	// talosctl upgrades from the oldest control plane component, not the oldest API server.
	p = on(t, "v1.38.1", "v1.37.4", patched(cp1))
	p.components(t, cp1, "v1.37.4", "v1.37.4", "v1.36.8", "v1.36.8")
	p.refused(t, changeRefused("v1.36.8 and v1.37.4", "v1.38.1", cp1, skip("v1.37")))
}

func TestSyncRefusesAMadeControlPlaneMoreThanOneMinorFromAnotherAPIServer(t *testing.T) {
	p := on(t, "v1.35.9", "v1.37.4", remade(cp3)...)
	p.silence(cp3)
	p.refused(t, cp3+" would join on Kubernetes v1.35.9 while small-cp-1, small-cp-2 and small-worker-1 run the kubelet of v1.37.4. "+notAMinorNewer+" "+backTo("v1.37.4")+"\n"+
		joinRefused(cp3, "v1.35.9", "small-cp-1 and small-cp-2", "run", "v1.37.4", "The API servers of a cluster must be within one minor.", backTo("v1.37.4")))

	// A made worker has no API server.
	p = on(t, "v1.35.9", "v1.37.4", remade(wk1)...)
	p.passes(t)
}

func TestSyncRefusesAMadeControlPlaneAMinorOlderThanARunningKubelet(t *testing.T) {
	p := on(t, "v1.36.8", "v1.37.4", remade(cp3)...)
	p.silence(cp3)
	p.components(t, wk1, "v1.36.8")
	want := cp3 + " would join on Kubernetes v1.36.8 while small-cp-1 and small-cp-2 run the kubelet of v1.37.4. " + notAMinorNewer + " " + backTo("v1.37.4")
	p.refused(t, want)
}

func TestSyncDoesAsBeforeWhereThePlanCannotBreakThePolicy(t *testing.T) {
	cluster := func(actions ...string) planned {
		return planned{address: "module.talos_cluster.talos_cluster.this", typ: "talos_cluster", name: "this", actions: actions}
	}
	t.Run("a new cluster", func(t *testing.T) {
		p := on(t, "v1.37.4", "v1.36.8", append(append(added(cp1), added(wk1)...), cluster("create"))...)
		p.passes(t)
		if got := p.asked(t); len(got) != 0 {
			t.Errorf("asked %v", got)
		}
	})
	t.Run("every node on the file's version", func(t *testing.T) {
		p := on(t, "v1.37.4", "v1.37.4", append(patchedAll(), added(wk2)...)...)
		p.topology(t, "v1.37.4", cp1, cp2, cp3, wk1, wk2)
		p.passes(t)
	})
	t.Run("a tainted bootstrap is not a new cluster", func(t *testing.T) {
		p := on(t, "v1.37.4", "v1.36.8", cluster("delete", "create"), patched(cp1))
		p.upgrades(t)
	})
}

func TestSyncDecidesByTheNodesThatAnswerAndNamesThoseThatDoNot(t *testing.T) {
	p := on(t, "v1.37.4", "v1.36.8", patchedAll()...)
	p.silence(wk1)
	p.upgrades(t, worker1Unread+"\n", " 1. Kubernetes v1.36.8 -> v1.37.4, one component and one node at a time\n")
}

func TestSyncAsksEveryNodeAtOnceAndGivesUpAtTheLimit(t *testing.T) {
	t.Cleanup(func() { clusterhealth.AnswerLimit = 20 * time.Second })
	t.Run("at once", func(t *testing.T) {
		clusterhealth.AnswerLimit = 10 * time.Second
		p := on(t, "v1.37.4", "v1.37.3", patched(cp1), patched(wk1))
		// Each node answers only once the other was asked too.
		for node, other := range map[string]string{cp1: wk1, wk1: cp1} {
			p.script(t, node, ": >"+p.answers+"/started-"+node+"\nuntil [ -e "+p.answers+"/started-"+other+" ]; do sleep 0.01; done\ncat "+p.answers+"/config-"+addresses[node]+"\n")
		}
		out := p.passes(t, "this plan also moves small-cp-1 and small-worker-1", notBrought("small-cp-2 and small-cp-3", "v1.37.4"))
		if strings.Contains(out, "could not read") {
			t.Errorf("a node was asked after the other:\n%s", out)
		}
	})
	t.Run("a node that does not answer", func(t *testing.T) {
		clusterhealth.AnswerLimit = 5 * time.Second
		p := on(t, "v1.37.4", "v1.37.4", patched(cp1))
		p.script(t, wk1, "exec sleep 60\n")
		start := time.Now()
		p.passes(t, worker1Unread)
		if time.Since(start) > 30*time.Second {
			t.Error("it waited past the limit")
		}
	})
}

func TestSyncWithNoNodeAnsweringGoesOnAndSaysSo(t *testing.T) {
	for name, script := range map[string]string{
		"it fails":                   `echo "` + held + `"; echo "rpc error: connection refused" >&2; exit 1`,
		"its answer is not YAML":     `echo '{` + held + `'`,
		"its answer is not a config": `echo '` + held + `'`,
		"its config names no image":  `printf 'spec: |\n  token: ` + held + `\n'`,
		"its config is not YAML":     `printf 'spec: |\n  {` + held + `\n'`,
		"its image is not a string":  `printf 'spec: |\n  kind: KubeletConfig\n  image: [` + held + `]\n'`,
		"its image has no version":   `printf 'spec: |\n  kind: KubeletConfig\n  image: registry.example.com:5000/kubelet\n'`,
	} {
		t.Run(name, func(t *testing.T) {
			p := on(t, "v1.37.4", "v1.36.8", append(patchedAll(), added(wk2)...)...)
			p.topology(t, "v1.37.4", cp1, cp2, cp3, wk1, wk2)
			for _, n := range []string{cp1, cp2, cp3, wk1} {
				p.script(t, n, script+"\n")
			}
			out := p.passes(t, anyNodeUnread)
			if strings.Count(out, anyNodeUnread) != 1 || strings.Contains(out, "small-worker-1 (10") {
				t.Errorf("more than the one line:\n%s", out)
			}
		})
	}
	t.Run("before it asks", func(t *testing.T) {
		p := on(t, "v1.37.4", "v1.36.8", patched(cp1))
		for _, n := range []string{cp1, cp2, cp3, wk1} {
			p.silence(n)
		}
		out, err := p.sync(t, interact.AsTerminal(strings.NewReader("n\n")))
		if err != nil || strings.Index(out, anyNodeUnread) > strings.Index(out, "[y/N]") || !strings.Contains(out, anyNodeUnread) {
			t.Errorf("%v:\n%s", err, out)
		}
	})
}

func TestSyncRefusesAMadeNodeMoreThanThreeMinorsBehindAnAPIServer(t *testing.T) {
	p := on(t, "v1.33.9", "v1.37.4", added(wk2)...)
	p.topology(t, "v1.33.9", cp1, cp2, cp3, wk1, wk2)
	p.refused(t, joinRefused(wk2, "v1.33.9", everyCP, "run", "v1.37.4", notThreeOlder, backTo("v1.37.4")))

	p = on(t, "v1.34.9", "v1.37.4", added(wk2)...)
	p.topology(t, "v1.34.9", cp1, cp2, cp3, wk1, wk2)
	p.passes(t)
}
