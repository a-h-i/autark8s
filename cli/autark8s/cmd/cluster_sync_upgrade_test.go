// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/upgrade"
)

const (
	wouldSnapshot  = " 1. etcd snapshot, saved encrypted in the current folder\n      create ci-<time>.snap.zst.age\n"
	wouldUpgrade   = wouldSnapshot + " 2. Kubernetes v1.36.8 -> v1.37.4, one component and one node at a time    after 1\n"
	afterAFailure  = "What needs a step that fails is held, and the rest goes on.\n"
	upgradeAndMake = "upgrade ci to Kubernetes v1.37.4 and then make these changes? [y/N] "
	nowThePlan     = "all 4 nodes of ci are Ready on Kubernetes v1.37.4\nupgraded ci to Kubernetes v1.37.4: now the plan's changes\n"
	stillRuns      = "nothing changed: ci still runs Kubernetes v1.36.8"
	cp2Healthy     = "the upgrade carries on from there once small-cp-2 (10.32.1.12) is healthy\n"
	stopDryRun     = talosFailed + "; no version changed"
)

// behindAMinor is a project whose nodes run v1.36.8, whose file says v1.37.4 and whose plan patches every node.
func behindAMinor(t *testing.T) skewProject {
	t.Helper()
	return on(t, "v1.37.4", "v1.36.8", patchedAll()...)
}

// staleFile makes a rendered file stale, so the sync has a file to write.
func (p skewProject) staleFile(t *testing.T) {
	t.Helper()
	p.write(t, "kubernetes/ci/cluster-vars.yaml", "stale: true\n")
}

func lastLine(out string) string {
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	return lines[len(lines)-1]
}

// untouched requires that the sync ran no apply, wrote no file and, unless dry is true, ran no talosctl upgrade-k8s at all.
func (p skewProject) untouched(t *testing.T, files string, dry bool) {
	t.Helper()
	calls := p.calls(t)
	if slices.Contains(calls, "tofu:apply") || slices.Contains(calls, "snapshot") || slices.Contains(calls, "upgrade:run") || slices.Contains(calls, "upgrade:dry") != dry {
		t.Errorf("ran %v", calls)
	}
	if p.files(t) != files {
		t.Error("it wrote files")
	}
}

func (p skewProject) asTerminal(t *testing.T, answer string) (string, error) {
	t.Helper()
	return p.sync(t, interact.AsTerminal(strings.NewReader(answer+"\n")))
}

func TestOneSyncUpgradesAndThenAppliesThePlan(t *testing.T) {
	for name, c := range map[string]struct {
		in    func() io.Reader
		args  []string
		asked int
	}{
		"a yes":   {func() io.Reader { return interact.AsTerminal(strings.NewReader("y\n")) }, nil, 1},
		"--apply": {noTerminal, []string{"--apply"}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			p := behindAMinor(t)
			p.staleFile(t)
			out, err := p.sync(t, c.in(), c.args...)
			if err != nil {
				t.Fatalf("%v:\n%s", err, out)
			}
			calls := p.calls(t)
			if want := []string{"tofu:init", "tofu:plan", "tofu:show", "upgrade:dry", "snapshot", "upgrade:run", "tofu:apply"}; !slices.Equal(calls, want) {
				t.Errorf("ran %v, want %v", calls, want)
			}
			if strings.Count(out, "[y/N]") != c.asked || c.asked == 1 && !strings.Contains(out, upgradeAndMake) {
				t.Errorf("asked %d times:\n%s", strings.Count(out, "[y/N]"), out)
			}
			contains(t, out, "waiting for OpenTofu's plan of ci\n", "waiting for talosctl's dry run", wouldUpgrade, afterAFailure, nowThePlan, "commit and push")
			showsNoTool(t, out)
			if strings.Index(out, "upgraded ci") > strings.Index(out, "commit and push") {
				t.Errorf("the files were written before the upgrade:\n%s", out)
			}
		})
	}
}

// showsNoTool holds when neither OpenTofu's plan nor talosctl's dry run is in the output.
func showsNoTool(t *testing.T, out string) {
	t.Helper()
	for _, said := range []string{"THE PLAN", "skipped in dry-run"} {
		if strings.Contains(out, said) {
			t.Errorf("it shows %q:\n%s", said, out)
		}
	}
}

func TestANoOrADryRunChangesNoVersionAndNothingOfThePlan(t *testing.T) {
	for name, c := range map[string]struct {
		in   io.Reader
		last string
	}{
		"a no":        {interact.AsTerminal(strings.NewReader("n\n")), upgradeAndMake + stillRuns},
		"no terminal": {noTerminal(), "dry run: " + stillRuns + "; pass --apply to make the change"},
	} {
		t.Run(name, func(t *testing.T) {
			p := behindAMinor(t)
			p.staleFile(t)
			files := p.files(t)
			out, err := p.sync(t, c.in)
			if err != nil || lastLine(out) != c.last {
				t.Errorf("%v:\n%s", err, out)
			}
			contains(t, out, wouldUpgrade, afterAFailure)
			showsNoTool(t, out)
			p.untouched(t, files, true)
		})
	}
}

func TestABumpAloneUpgradesWithinAMinorAndAcrossOne(t *testing.T) {
	for _, version := range []string{"v1.36.9", "v1.37.4"} {
		t.Run(version, func(t *testing.T) {
			p := on(t, version, "v1.36.8", bumped(cp1), bumped(cp2), bumped(cp3), bumped(wk1))
			p.cluster().nodes(t, strings.ReplaceAll(testdata(t, "kubectl-get-nodes.json"), "v1.37.4", version))
			out := p.upgrades(t, "ci: 3 changes\n\n"+wouldSnapshot+" 2. Kubernetes v1.36.8 -> "+version+", one component and one node at a time    after 1\n 3. Machines                                                               after 2\n")
			contains(t, out, "upgraded ci to Kubernetes "+version+": now the plan's changes\n")
		})
	}
}

func TestASyncWithNothingToApplyUpgradesAlone(t *testing.T) {
	p := newSkewProject(t, "v1.37.4")
	p.runs(t, "v1.36.8", cp1, cp2, cp3, wk1)
	out, err := p.asTerminal(t, "y")
	if err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	contains(t, out, "ci: 2 changes\n\n"+wouldUpgrade+"\n",
		"upgrade ci to Kubernetes v1.37.4? [y/N] ", "upgraded ci to Kubernetes v1.37.4\n")
	if strings.Contains(out, "plan's changes") || strings.Contains(out, "matches its topology") {
		t.Errorf("got:\n%s", out)
	}
	if calls := p.calls(t); !slices.Equal(calls, []string{"tofu:init", "tofu:plan", "upgrade:dry", "snapshot", "upgrade:run"}) {
		t.Errorf("ran %v", calls)
	}
}

func TestSyncRefusesAFileTwoMinorsAheadOfABumpAlone(t *testing.T) {
	p := on(t, "v1.38.1", "v1.36.8", bumped(cp1), bumped(cp2), bumped(cp3), bumped(wk1))
	p.refused(t, "ci runs Kubernetes v1.36.8 and its file says v1.38.1. "+skip("v1.37"))
	if slices.Contains(p.calls(t), "upgrade:dry") {
		t.Error("it started a dry run")
	}
}

func TestWhatIsNotHealthyIsNamedBeforeTheQuestion(t *testing.T) {
	p := behindAMinor(t)
	p.cluster().unhealthyEtcd(t, "10.32.1.12")
	out, err := p.asTerminal(t, "y")
	if err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	named := "etcd is not healthy on small-cp-2 (10.32.1.12)\n" + halfwayLine
	if at := strings.Index(out, named); at < strings.Index(out, "waiting for talosctl's dry run") || at > strings.Index(out, upgradeAndMake) {
		t.Errorf("not after the dry run and above the question:\n%s", out)
	}
}

func TestADryRunThatDoesNotEndWellEndsTheSyncBeforeItsQuestion(t *testing.T) {
	for name, c := range map[string]struct {
		make func(t *testing.T, p skewProject)
		want string
	}{
		"talosctl fails": {func(t *testing.T, p skewProject) { p.cluster().replay(t, "dry", "skipped-minor") }, stopDryRun},
		"it passes the limit": {func(t *testing.T, p skewProject) {
			upgrade.Limit = time.Second
			p.cluster().hang(t, "dry", "dry-run", "", 0)
		}, "the dry run of ci was stopped: the start took more than 1s: talosctl showed no step; no version changed"},
		"no step is known": {func(t *testing.T, p skewProject) { p.cluster().script(t, "dry", "echo something else\n") },
			"autark8s can't follow this talosctl's steps: its dry run of ci showed none it knows, so nothing is upgraded. It follows the talosctl the platform pins"},
	} {
		for how, args := range map[string][]string{"asking": nil, "--apply": {"--apply"}} {
			t.Run(name+", "+how, func(t *testing.T) {
				p := behindAMinor(t)
				c.make(t, p)
				files := p.files(t)
				out, err := p.sync(t, interact.AsTerminal(strings.NewReader("y\n")), args...)
				if err == nil || err.Error() != c.want {
					t.Errorf("got %v", err)
				}
				if strings.Contains(out, "[y/N]") {
					t.Errorf("it asked:\n%s", out)
				}
				p.untouched(t, files, true)
			})
		}
	}
}

func TestAnUpgradeThatStopsLeavesThePlanAndTheNextSyncCarriesOn(t *testing.T) {
	for name, c := range map[string]struct {
		make       func(t *testing.T, p skewProject)
		error, way string
	}{
		"a kubelet takes too long": {func(t *testing.T, p skewProject) {
			upgrade.Limit = time.Second
			p.cluster().hang(t, "upgrade", "interrupted-at-a-kubelet", "waiting for kubelet", 2)
		}, "the upgrade of ci was stopped: kubelet on small-cp-2 (10.32.1.12) took more than 1s", cp2Healthy},
		"talosctl fails": {func(t *testing.T, p skewProject) { p.cluster().replay(t, "upgrade", "interrupted-at-a-kubelet") }, talosFailed, cp2Healthy},
		"the check finds a fault": {func(t *testing.T, p skewProject) {
			p.cluster().replay(t, "upgrade", "interrupted-at-a-kubelet")
			p.cluster().unhealthyEtcd(t, "10.32.1.12")
		}, talosFailed, "the upgrade carries on from there once that is fixed\n"},
	} {
		t.Run(name, func(t *testing.T) {
			p := behindAMinor(t)
			p.staleFile(t)
			c.make(t, p)
			out, err := p.sync(t, noTerminal(), "--apply")
			if err == nil || !strings.HasPrefix(err.Error(), c.error) {
				t.Errorf("got %v", err)
			}
			contains(t, out, "this run finished, on each node:\n", c.way, wayOnCI)
			if strings.Count(out, "autark8s cluster upgrade ci") != 1 {
				t.Errorf("it does not name the way on once:\n%s", out)
			}
			if calls := p.calls(t); slices.Contains(calls, "tofu:apply") {
				t.Errorf("it changed the machines: %v", calls)
			}
			if strings.Contains(p.read(t, "kubernetes/ci/cluster-vars.yaml"), "stale") {
				t.Error("it did not write the file")
			}

			upgrade.Limit = 10 * time.Minute
			p.cluster().serve(t)
			p.cluster().replay(t, "upgrade", "upgrade")
			p.upgrades(t, nowThePlan)
		})
	}
}

func TestAnInterruptStopsTheSync(t *testing.T) {
	t.Run("during the upgrade", func(t *testing.T) {
		p := behindAMinor(t)
		ready := filepath.Join(p.answers, "ready")
		p.cluster().script(t, "upgrade", p.cluster().output(t, "upgrade.out", cut(t, "interrupted-at-the-apiserver", "waiting for kube-apiserver pod update", 2), 1)+": >"+ready+"\nexec sleep 60\n")
		out, err := p.syncContext(interruptOnce(t, ready), t, noTerminal(), "--apply")
		if err == nil || err.Error() != "the upgrade of ci was cut off: context canceled" {
			t.Errorf("got %v", err)
		}
		contains(t, out, cp2Healthy)
		p.cluster().gone(t)
		if slices.Contains(p.calls(t), "tofu:apply") {
			t.Error("it applied the plan")
		}
	})
	t.Run("during the dry run", func(t *testing.T) {
		p := behindAMinor(t)
		ready := filepath.Join(p.answers, "ready")
		p.cluster().script(t, "dry", ": >"+ready+"\nexec sleep 60\n")
		files := p.files(t)
		out, err := p.syncContext(interruptOnce(t, ready), t, interact.AsTerminal(strings.NewReader("y\n")))
		if err == nil || !strings.Contains(err.Error(), "context canceled") || strings.Contains(out, "[y/N]") || strings.Contains(out, "wait for the upgrade") {
			t.Errorf("got %v:\n%s", err, out)
		}
		p.cluster().gone(t)
		p.untouched(t, files, true)
	})
	t.Run("during the read after the upgrade", func(t *testing.T) {
		p := behindAMinor(t)
		ready := filepath.Join(p.answers, "ready")
		u := p.cluster()
		u.script(t, "upgrade", u.output(t, "upgrade.out", recording(t, "upgrade").Stdout, 1)+u.becomes(t, "nodes", ": >"+ready+"\nexec sleep 60\n"))
		out, err := p.syncContext(interruptOnce(t, ready), t, noTerminal(), "--apply")
		if err == nil || err.Error() != "context canceled: ci is upgraded to Kubernetes v1.37.4" {
			t.Errorf("got %v:\n%s", err, out)
		}
		if slices.Contains(p.calls(t), "tofu:apply") {
			t.Error("it applied the plan")
		}
	})
}

func TestAKubeletBehindStopsThePlanAndAnotherFaultDoesNot(t *testing.T) {
	recorded := func(t *testing.T) string { return testdata(t, "kubectl-get-nodes.json") }
	t.Run("a kubelet behind", func(t *testing.T) {
		p := behindAMinor(t)
		p.cluster().duringTheUpgrade(t, p.cluster().becomes(t, "nodes.out", behind(t, recorded(t), "small-worker-1")))
		out, err := p.sync(t, noTerminal(), "--apply")
		const want = "ci is not on Kubernetes v1.37.4 on every node"
		if err == nil || err.Error() != want {
			t.Errorf("got %v:\n%s", err, out)
		}
		if slices.Contains(p.calls(t), "tofu:apply") {
			t.Error("it applied the plan")
		}
	})
	for name, change := range map[string]func(t *testing.T, u upgradeProject) string{
		"a node not Ready": func(t *testing.T, u upgradeProject) string {
			return u.becomes(t, "nodes.out", kubeNodes(t, "False", "small-worker-1"))
		},
		"an unhealthy etcd": func(t *testing.T, u upgradeProject) string {
			return u.becomes(t, "services-10.32.1.12.out", testdata(t, "talosctl-get-services-unhealthy.yaml"))
		},
		"a read that fails": func(t *testing.T, u upgradeProject) string { return u.becomes(t, "nodes", "exit 1\n") },
	} {
		t.Run(name, func(t *testing.T) {
			p := behindAMinor(t)
			p.cluster().duringTheUpgrade(t, change(t, p.cluster()))
			p.upgrades(t, "upgraded ci to Kubernetes v1.37.4: now the plan's changes\n")
		})
	}
}

func TestAPlanThatCannotBeAppliedAfterTheUpgradeIsNotMadeAgain(t *testing.T) {
	p := behindAMinor(t)
	p.answer(t, "apply", "1")
	out, err := p.sync(t, noTerminal(), "--apply")
	if err == nil {
		t.Fatal("the sync succeeded")
	}
	contains(t, out, "THE APPLY", " 2. done     Kubernetes v1.36.8 -> v1.37.4, one component and one node at a time\n", " FAILED   Machines\n",
		"To go on: fix what failed, then run `autark8s cluster sync ci` again. It lists only what is left.\n")
	calls := p.calls(t)
	if strings.Count(strings.Join(calls, " "), "tofu:plan") != 1 {
		t.Errorf("ran %v", calls)
	}
}

// lostCP3 is a project halfway through the upgrade whose small-cp-3 is gone with its disk, with the plan's other changes.
func lostCP3(t *testing.T, changes ...planned) skewProject {
	t.Helper()
	p := halfway(t, append(remade(cp3), changes...)...)
	p.silence(cp3)
	return p
}

const lostCP3Change = "No upgrade runs without small-cp-3: take the change of the machine configs out, sync, then put it back and sync again."

func TestSyncRefusesAConfigChangeAcrossAMinorBesideALostNode(t *testing.T) {
	others := "small-cp-1, small-cp-2 and small-worker-1"
	p := lostCP3(t, patched(cp1), patched(cp2), patched(wk1))
	refusal := changeRefused("v1.36.8 and v1.37.4", "v1.37.4", others, lostCP3Change)
	p.refused(t, refusal)

	// Both a lost node made again while an API server is behind, and a change across a minor.
	p = on(t, "v1.37.4", "v1.36.8", append(remade(cp3), patched(cp1), patched(cp2), patched(wk1))...)
	p.silence(cp3)
	p.refused(t, changeRefused("v1.36.8", "v1.37.4", others, lostCP3Change)+"\n"+
		joinRefused(cp3, "v1.37.4", "small-cp-1 and small-cp-2", "run", "v1.36.8", notAMinorNewer, without(cp3, "v1.36.8")))
}

func TestSyncStartsALostNodeWhoseDiskIsThereOnAnyVersion(t *testing.T) {
	vm := vmChange(wk1, "create")
	p := on(t, "v1.37.4", "v1.36.8", vm)
	p.silence(wk1)
	p.passes(t, worker1Unread, "this sync brings back small-worker-1 first. To upgrade "+everyCP+" to Kubernetes v1.37.4, run `autark8s cluster sync ci` again once all nodes are ready.")
	if slices.Contains(p.calls(t), "upgrade:dry") {
		t.Error("it started a dry run")
	}
}

func TestSyncStartsAStoppedVMAndUpgradesOnTheNextRun(t *testing.T) {
	start := startVM(cp3)
	p := on(t, "v1.37.4", "v1.37.3", start, bumped(cp1), bumped(cp2), bumped(cp3), bumped(wk1))
	p.silence(cp3)
	admins := p.read(t, "autark8s.yaml")
	p.write(t, "autark8s.yaml", strings.TrimSuffix(admins, snapshotAdmin))
	trace, out, err := p.traced(t, "--apply")
	if calls := p.calls(t); err != nil || !slices.Equal(calls, []string{"tofu:init", "tofu:plan", "tofu:show", "tofu:apply"}) {
		t.Fatalf("%v, ran %v:\n%s", err, calls, out)
	}
	contains(t, out, "START small-cp-3 on h6, which is not running", "this sync brings back small-cp-3 first",
		"run `autark8s cluster sync ci` again once all nodes are ready")
	contains(t, trace, "OpenTofu brings back small-cp-3")

	p.write(t, "autark8s.yaml", admins)
	p.runs(t, "v1.37.3", cp3)
	p.answer(t, "plan", "0")
	out, err = p.sync(t, noTerminal(), "--apply")
	if calls := p.calls(t); err != nil || !slices.Equal(calls, []string{"tofu:init", "tofu:plan", "upgrade:dry", "snapshot", "upgrade:run"}) {
		t.Fatalf("%v, ran %v:\n%s", err, calls, out)
	}
	contains(t, out, "Kubernetes v1.37.3 -> v1.37.4")
}

func TestSyncRefusesToStartAWorkerWithAConfigNewerThanTheAPIServers(t *testing.T) {
	start := startVM(wk1)
	p := on(t, "v1.37.4", "v1.36.8", start, patched(wk1))
	p.silence(wk1)
	p.refused(t, joinRefused(wk1, "v1.37.4", everyCP, "run", "v1.36.8", notAMinorNewer, without(wk1, "v1.36.8")))
}

func TestSyncChecksTheVersionGivenToASilentNode(t *testing.T) {
	t.Run("a stopped control plane behind the kubelets", func(t *testing.T) {
		p := on(t, "v1.36.8", "v1.37.4", startVM(cp3), patched(cp3))
		p.silence(cp3)
		p.refused(t, cp3+" would join on Kubernetes v1.36.8 while small-cp-1, small-cp-2 and small-worker-1 run the kubelet of v1.37.4. "+notAMinorNewer+" "+backTo("v1.37.4"))
	})
	t.Run("a stopped control plane two minors behind the API servers", func(t *testing.T) {
		p := on(t, "v1.35.9", "v1.37.4", startVM(cp3), patched(cp3))
		p.silence(cp3)
		p.refused(t, cp3+" would join on Kubernetes v1.35.9 while small-cp-1, small-cp-2 and small-worker-1 run the kubelet of v1.37.4. "+notAMinorNewer+" "+backTo("v1.37.4")+"\n"+
			joinRefused(cp3, "v1.35.9", "small-cp-1 and small-cp-2", "run", "v1.37.4", "The API servers of a cluster must be within one minor.", backTo("v1.37.4")))
	})
	t.Run("a stopped worker four minors behind", func(t *testing.T) {
		p := on(t, "v1.33.9", "v1.37.4", startVM(wk1), patched(wk1))
		p.silence(wk1)
		p.refused(t, joinRefused(wk1, "v1.33.9", everyCP, "run", "v1.37.4", notThreeOlder, backTo("v1.37.4")))
	})
	t.Run("a silent worker beside a stopped control plane", func(t *testing.T) {
		p := on(t, "v1.37.4", "v1.36.8", startVM(cp3), patched(wk1))
		p.silence(cp3)
		p.silence(wk1)
		p.refused(t, joinRefused(wk1, "v1.37.4", "small-cp-1 and small-cp-2", "run", "v1.36.8", notAMinorNewer, without(cp3, "v1.36.8")))
	})
}

func TestSyncNamesTheNextMinorBesideAStoppedVM(t *testing.T) {
	p := on(t, "v1.38.1", "v1.36.8", startVM(cp3), bumped(cp3))
	p.silence(cp3)
	p.refused(t, "ci runs Kubernetes v1.36.8 and its file says v1.38.1. "+skip("v1.37"))
	p.plans(t, startVM(cp3), patched(cp3))
	p.refused(t, joinRefused(cp3, "v1.38.1", "small-cp-1 and small-cp-2", "run", "v1.36.8", notAMinorNewer, skip("v1.37")+ifLost("v1.36.8")))
}

func TestSyncUpgradesBeforeRestartingARunningVM(t *testing.T) {
	p := on(t, "v1.37.4", "v1.36.8", vmChange(wk1, "update"))
	p.upgrades(t, "RESTART small-worker-1 on h6, to change its VM")
}

func TestSyncOffersNoWayBackBesideALostNode(t *testing.T) {
	vm := vmChange(wk1, "create")
	p := on(t, "v1.37.3", "v1.37.4", vm)
	p.silence(wk1)
	p.refused(t, newerRefused("v1.37.4", "v1.37.3", "To keep what runs, set kubernetes_version to v1.37.4 (the newest the nodes run), then sync again."))
}

func TestAFailedDryRunNamesANodeTheFileDoesNotListAndTheNextSyncUpgrades(t *testing.T) {
	p := behindAMinor(t)
	p.plans(t, machineChange(cp3, false, "delete"))
	p.topology(t, "v1.37.4", cp1, cp2, wk1)
	p.cluster().replay(t, "dry", "skipped-minor")
	p.cluster().notReady(t, "small-cp-3")
	out, err := p.sync(t, noTerminal(), "--apply")
	if err == nil || err.Error() != stopDryRun {
		t.Errorf("got %v", err)
	}
	// One way on for one node: the line on the node the file does not have, not the runbook's.
	if strings.Contains(out, "gone-for-good") {
		t.Errorf("got:\n%s", out)
	}
	contains(t, out, "small-cp-3 is not in the cluster's file, but Kubernetes still lists it. If it is gone for good, run `kubectl delete node small-cp-3`, then sync again\n")

	p.cluster().nodes(t, without3(t))
	p.cluster().replay(t, "dry", "dry-run")
	p.upgrades(t)
}

func TestAFailedDryRunAdvisesToDeleteOnlyTheNodeTheFileDoesNotList(t *testing.T) {
	p := behindAMinor(t)
	p.plans(t, machineChange(cp3, false, "delete"))
	p.topology(t, "v1.37.4", cp1, cp2, wk1)
	p.cluster().replay(t, "dry", "skipped-minor")
	p.cluster().notReady(t, wk1, cp3)
	out, err := p.sync(t, noTerminal(), "--apply")
	if err == nil || err.Error() != stopDryRun {
		t.Errorf("got %v", err)
	}
	contains(t, out, workerLine)
	if got := strings.Count(out, "kubectl delete node "); got != 1 || !strings.Contains(out, "`kubectl delete node small-cp-3`") {
		t.Errorf("%d nodes to delete in:\n%s", got, out)
	}
}

// heldFix is the line on a fix that may wait in the plan, for nodes that run v1.36.8.
const heldFix = "this plan's machine config changes wait for the upgrade. If one of them fixes what talosctl said, " +
	"set kubernetes_version back to v1.36.8 and sync, then set it forward and sync again\n"

func TestAFailedDryRunNamesTheWayOnForAFixThatWaitsInThePlan(t *testing.T) {
	for how, args := range map[string][]string{"asking": nil, "--apply": {"--apply"}} {
		t.Run(how, func(t *testing.T) {
			p := behindAMinor(t)
			p.cluster().replay(t, "dry", "skipped-minor")
			p.plans(t, append(patchedAll(), planned{
				address: `module.host["h6"].module.vm["small-worker-1"].libvirt_volume.data["fast"]`,
				typ:     "libvirt_volume", name: "data", index: "fast", actions: []string{"delete"},
			})...)
			files := p.files(t)
			traceFile := filepath.Join(t.TempDir(), "sync.trace")
			var shown transcript
			cmd := NewWith("test", func(string) release.Verifier { return fakeVerifier{} })
			stdout := &stream{to: &shown, name: "out"}
			stderr := &stream{to: &shown, name: "err"}
			cmd.SetOut(stdout)
			cmd.SetErr(stderr)
			cmd.SetIn(interact.AsTerminal(strings.NewReader("y\n")))
			cmd.SetArgs(append([]string{"--project", p.root, "cluster", "sync", "ci", "--trace", traceFile}, args...))
			err := cmd.ExecuteContext(t.Context())
			if err == nil || err.Error() != stopDryRun {
				t.Errorf("got %v", err)
			}
			out := shown.text.String()
			inOrder(t, out,
				`^out\|  1\. etcd snapshot, saved encrypted in the current folder$`,
				`^out\|  2\. Kubernetes v1\.36\.8 -> v1\.37\.4.*after 1$`,
				`^out\|  3\. Machines +after 2$`,
				"^out\\| +DELETE small-worker-1's data disk `fast` on h6$",
				`^err\| waiting for talosctl's dry run`,
				`^err\| unsupported upgrade path 1\.37->1\.39`,
				`^err\| this plan's machine config changes wait for the upgrade`,
				`^err\| No planned changes were applied\.$`)
			contains(t, out, "err| "+heldFix)
			if strings.Contains(out, "out| this plan's machine config changes wait for the upgrade") ||
				strings.Contains(out+string(stdout.part)+string(stderr.part), "[y/N]") ||
				strings.Contains(out, "this deletes volumes of ci:") {
				t.Errorf("the sync went on after the preview failed:\n%s", out)
			}
			p.untouched(t, files, true)

			trace, unread := os.ReadFile(traceFile)
			if unread != nil {
				t.Fatal(unread)
			}
			inOrder(t, string(trace),
				at+`plan:$`, `^     1\. etcd snapshot, saved encrypted in the current folder$`,
				`^     2\. Kubernetes v1\.36\.8 -> v1\.37\.4.*after 1$`,
				"^ +DELETE small-worker-1's data disk `fast` on h6$",
				at+`command \d+: talosctl .* upgrade-k8s .* --dry-run$`,
				at+`sync ended: talosctl upgrade-k8s failed with exit status 1`)
			if strings.Contains(string(trace), "  asked:") || strings.Contains(string(trace), "  step ") {
				t.Errorf("the trace shows confirmation or execution after the failure:\n%s", trace)
			}
			t.Log(out + "err| autark8s: " + err.Error())
		})
	}
}

func TestTheWayOnForAWaitingFixIsLeftOutWhereItWouldMislead(t *testing.T) {
	failing := func(t *testing.T, p skewProject) { p.cluster().replay(t, "dry", "skipped-minor") }
	for name, project := range map[string]func(t *testing.T) skewProject{
		"a plan that changes no config beyond the version": func(t *testing.T) skewProject {
			p := on(t, "v1.37.4", "v1.36.8", bumped(cp1), bumped(cp2), bumped(cp3), bumped(wk1))
			failing(t, p)
			return p
		},
		"nodes on more than one version": func(t *testing.T) skewProject {
			p := behindAMinor(t)
			p.runs(t, "v1.37.4", cp1)
			failing(t, p)
			return p
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := project(t)
			out, err := p.sync(t, noTerminal(), "--apply")
			if err == nil || !strings.HasPrefix(err.Error(), talosFailed) || strings.Contains(out, "wait for the upgrade") {
				t.Errorf("got %v:\n%s", err, out)
			}
		})
	}
}

// without3 is the recorded list of nodes without small-cp-3.
func without3(t *testing.T) string {
	t.Helper()
	var all map[string]any
	if err := json.Unmarshal([]byte(testdata(t, "kubectl-get-nodes.json")), &all); err != nil {
		t.Fatal(err)
	}
	all["items"] = slices.DeleteFunc(all["items"].([]any), func(item any) bool {
		return item.(map[string]any)["metadata"].(map[string]any)["name"] == cp3
	})
	out, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// movesConfigs is a script that leaves every machine config of the four nodes naming the file's version.
func (p skewProject) movesConfigs(t *testing.T) string {
	t.Helper()
	var script string
	for _, n := range []string{cp1, cp2, cp3, wk1} {
		versions := []string{"v1.37.4"}
		if strings.Contains(n, "-cp-") {
			versions = slices.Repeat(versions, 4)
		}
		p.answer(t, "moved-"+addresses[n], config(versions...))
		script += "cp " + p.answers + "/moved-" + addresses[n] + " " + p.answers + "/config-" + addresses[n] + "\n"
	}
	return script
}

const wayOnCI = "To go on: fix what failed, then run `autark8s cluster upgrade ci`, then `autark8s cluster sync ci`. The sync lists only what is left.\n"

func TestAStopWithEveryConfigOnTheVersionNamesTheUpgradeCommand(t *testing.T) {
	p := behindAMinor(t)
	p.cluster().script(t, "upgrade", p.movesConfigs(t)+"exit 1\n")
	out, err := p.sync(t, noTerminal(), "--apply")
	if err == nil {
		t.Fatalf("it succeeded:\n%s", out)
	}
	contains(t, out, "the upgrade carries on from there once ", wayOnCI)
	if strings.Contains(out, "sync ci` again") {
		t.Errorf("it says a next sync carries on:\n%s", out)
	}
	// The next sync finds nothing due, which is why it is not the way on.
	p.calls(t)
	out, err = p.sync(t, noTerminal(), "--apply")
	if calls := p.calls(t); err != nil || slices.Contains(calls, "upgrade:dry") {
		t.Errorf("%v, ran %v:\n%s", err, calls, out)
	}
}

func TestAKubeletLeftBehindWithEveryConfigOnTheVersionNamesTheUpgradeCommand(t *testing.T) {
	p := behindAMinor(t)
	p.cluster().script(t, "upgrade", p.movesConfigs(t))
	p.cluster().nodes(t, strings.Replace(testdata(t, "kubectl-get-nodes.json"), "v1.37.4", "v1.36.8", 1))
	out, err := p.sync(t, noTerminal(), "--apply")
	const want = "ci is not on Kubernetes v1.37.4 on every node"
	contains(t, out, wayOnCI)
	if err == nil || err.Error() != want || slices.Contains(p.calls(t), "tofu:apply") {
		t.Errorf("got %v\nwant %s\n%s", err, want, out)
	}
}

func TestControlPlanesThePlanAddsDoNotCountForTheQuorum(t *testing.T) {
	p := on(t, "v1.37.4", "v1.36.8", append(added(cp2), added(cp3)...)...)
	p.topology(t, "v1.37.4", cp1, cp2, cp3, wk1)
	p.cluster().members(t, cp1)
	p.cluster().unhealthyEtcd(t, "10.32.1.12")
	p.cluster().unhealthyEtcd(t, "10.32.1.13")
	p.upgrades(t)
}

func TestTwoControlPlanesWithOneUnhealthyHaveNoQuorum(t *testing.T) {
	p := on(t, "v1.37.4", "v1.36.8", bumped(cp1), bumped(cp2), bumped(wk1))
	p.topology(t, "v1.37.4", cp1, cp2, wk1)
	p.cluster().members(t, cp1, cp2)
	p.cluster().noLeader(t, cp1, cp2)
	p.cluster().unhealthyEtcd(t, "10.32.1.12")
	out, err := p.sync(t, noTerminal(), "--apply")
	if calls := p.calls(t); err != nil || slices.Contains(calls, "upgrade:dry") {
		t.Errorf("%v, ran %v:\n%s", err, calls, out)
	}
	contains(t, out, "etcd of ci has no quorum")
}

// A node whose disk and VM are replaced while it runs is not lost.
func TestSyncUpgradesAheadOfANodeReplacedWhileItRuns(t *testing.T) {
	vm := vmChange(wk1, "delete", "create")
	p := on(t, "v1.37.4", "v1.36.8", bumped(wk1), vm, volumeMade(wk1, "delete", "create"))
	p.upgrades(t)
}

func TestNoUpgradeWhileEtcdHasNoQuorum(t *testing.T) {
	noQuorum := func(t *testing.T, file string, changes ...planned) skewProject {
		t.Helper()
		p := on(t, file, "v1.36.8", changes...)
		p.cluster().noLeader(t, cp1, cp2, cp3)
		p.cluster().unhealthyEtcd(t, "10.32.1.12")
		p.cluster().unhealthyEtcd(t, "10.32.1.13")
		return p
	}
	t.Run("a bump alone is applied as it is", func(t *testing.T) {
		p := noQuorum(t, "v1.37.4", bumped(cp1), bumped(cp2), bumped(cp3), bumped(wk1))
		out, err := p.sync(t, noTerminal(), "--apply")
		if err != nil {
			t.Fatalf("%v:\n%s", err, out)
		}
		contains(t, out, "etcd of ci has no quorum, so this sync does not upgrade: run `autark8s cluster sync ci` again once etcd is recovered\n")
		if calls := p.calls(t); slices.Contains(calls, "upgrade:dry") || strings.Contains(out, "one component and one node at a time") {
			t.Errorf("ran %v:\n%s", calls, out)
		}
	})
	t.Run("a config change across a minor is refused", func(t *testing.T) {
		p := noQuorum(t, "v1.37.4", patchedAll()...)
		p.refused(t, changeRefused("v1.36.8", "v1.37.4", everyNode,
			"No upgrade runs without an etcd quorum: take the change of the machine configs out, sync, then put it back and sync again once etcd is recovered."))
	})
	t.Run("an added node is refused", func(t *testing.T) {
		p := noQuorum(t, "v1.37.4", added(wk2)...)
		p.topology(t, "v1.37.4", cp1, cp2, cp3, wk1, wk2)
		p.refused(t, joinRefused(wk2, "v1.37.4", everyCP, "run", "v1.36.8", notAMinorNewer,
			"No upgrade runs without an etcd quorum: set kubernetes_version back to v1.36.8, sync, then set it forward and sync again once etcd is recovered."))
	})
	t.Run("a sole voter must be healthy", func(t *testing.T) {
		p := on(t, "v1.37.4", "v1.36.8", bumped(cp1), bumped(wk1))
		p.topology(t, "v1.37.4", cp1, wk1)
		p.cluster().members(t, cp1)
		p.cluster().noLeader(t, cp1)
		p.cluster().unhealthyEtcd(t, "10.32.1.10")
		p.omitsUpgrade(t, "etcd of ci has no quorum", "small-cp-1 (10.32.1.10)")
	})
}

// newerRefused is the refusal of a plan that makes and changes no node while a node is newer than the file.
func newerRefused(runs, file, way string) string {
	return "ci runs Kubernetes " + runs + " and its file says " + file + ". This plan changes no node, so it would not take them back. " + way
}

// patchBack is the way on for a file a patch behind, where the newest the nodes run is newest.
func patchBack(newest, file string) string {
	return "To keep what runs, set kubernetes_version to " + newest + " (the newest the nodes run), then sync again. To go back to " + file + ", run `autark8s cluster upgrade ci`."
}

func TestSyncNeverGoesBackAVersion(t *testing.T) {
	all := []planned{bumped(cp1), bumped(cp2), bumped(cp3), bumped(wk1)}
	for name, c := range map[string]struct {
		file, runs string
		changes    []planned
		want       string
	}{
		"a minor behind":                {"v1.36.8", "v1.37.4", all, newerRefused("v1.37.4", "v1.36.8", backTo("v1.37.4"))},
		"a minor behind, nothing to do": {"v1.36.8", "v1.37.4", nil, newerRefused("v1.37.4", "v1.36.8", backTo("v1.37.4"))},
		"a patch behind":                {"v1.37.3", "v1.37.4", all, newerRefused("v1.37.4", "v1.37.3", patchBack("v1.37.4", "v1.37.3"))},
	} {
		t.Run(name+" is refused", func(t *testing.T) {
			p := on(t, c.file, c.runs, c.changes...)
			p.refused(t, c.want)
			if slices.Contains(p.calls(t), "upgrade:dry") {
				t.Error("it started a dry run")
			}
		})
	}
	t.Run("a node newer than the file holds the others back", func(t *testing.T) {
		p := on(t, "v1.37.4", "v1.36.8", bumped(cp1))
		p.runs(t, "v1.37.5", wk1)
		p.refused(t, newerRefused("v1.36.8 and v1.37.5", "v1.37.4", patchBack("v1.37.5", "v1.37.4")))
	})
	t.Run("a patch behind with a config change moves the nodes", func(t *testing.T) {
		p := on(t, "v1.37.3", "v1.37.4", patchedAll()...)
		p.passes(t, "this plan also moves "+everyNode+" from Kubernetes v1.37.4 to v1.37.3")
	})
	for name, file := range map[string]string{"a minor": "v1.36.8", "a patch": "v1.37.3"} {
		t.Run(name+" behind with a node added is applied", func(t *testing.T) {
			p := on(t, file, "v1.37.4", added(wk2)...)
			p.topology(t, file, cp1, cp2, cp3, wk1, wk2)
			out, err := p.sync(t, noTerminal(), "--apply")
			if calls := p.calls(t); err != nil || !slices.Contains(calls, "tofu:apply") {
				t.Errorf("%v, ran %v:\n%s", err, calls, out)
			}
		})
	}
	t.Run("with no node answering nothing is refused", func(t *testing.T) {
		p := on(t, "v1.36.8", "v1.37.4", all...)
		for _, n := range []string{cp1, cp2, cp3, wk1} {
			p.silence(n)
		}
		p.passes(t, anyNodeUnread)
	})
}

func TestWithNoNodeAnsweringNothingUpgrades(t *testing.T) {
	p := newSkewProject(t, "v1.37.4")
	out, err := p.sync(t, noTerminal(), "--apply")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, anyNodeUnread, "ci matches its topology: nothing changed")
	if calls := p.calls(t); slices.Contains(calls, "upgrade:dry") {
		t.Errorf("ran %v", calls)
	}
}

// The command runs in a process of its own here, so that its standard output is a real pipe whose reader goes away.
func TestSyncWaitsForTalosctlWhenTheReaderOfItsOutputIsGone(t *testing.T) {
	if root := os.Getenv("AUTARK8S_TEST_SYNC_IN"); root != "" {
		cmd := NewWith("test", func(string) release.Verifier { return fakeVerifier{} })
		cmd.SetArgs([]string{"--project", root, "cluster", "sync", "ci", "--apply"})
		_ = cmd.Execute()
		os.Exit(0) // before the test runner prints into the closed pipe
	}
	p := behindAMinor(t)
	started, closed, ended := filepath.Join(p.answers, "started"), filepath.Join(p.answers, "closed"), filepath.Join(p.answers, "ended")
	p.cluster().script(t, "upgrade", ": >"+started+"\nwhile [ ! -e "+closed+" ]; do sleep 0.05; done\necho 'updating manifests'\nsleep 1\n: >"+ended+"\n")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$")
	child.Env = append(os.Environ(), "AUTARK8S_TEST_SYNC_IN="+p.root)
	out, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = io.Copy(io.Discard, out) }()
	for _, err := os.Stat(started); err != nil && ctx.Err() == nil; _, err = os.Stat(started) {
		time.Sleep(10 * time.Millisecond)
	}
	out.Close()
	writeFile(t, closed, "")
	_ = child.Wait()
	if _, err := os.Stat(ended); err != nil {
		t.Error("the command ended before talosctl did")
	}
}
