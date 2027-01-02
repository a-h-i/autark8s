// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
)

var commandFolder, _ = os.Getwd()

const snapshotAdmin = "admins: { test: { age_key: age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p } }\n"

func (p upgradeProject) snapshotAnswer(t *testing.T) {
	t.Helper()
	p.script(t, "db", string(etcdSnapshot(t, etcdState{})))
	p.script(t, "snapshot", "cp "+p.answers+"/db \"$7\"\n")
}

const upgradePlan = "\nsmall: 2 changes\n\n 1. etcd snapshot, saved encrypted in the current folder\n      create small-<time>.snap.zst.age\n 2. Kubernetes v1.37.4, one component and one node at a time    after 1\n\n" + afterAFailure + "\n"

func savedLine(t *testing.T) string {
	t.Helper()
	return "saved an etcd snapshot from small-cp-1 in " + savedSnapshot(t, "small") + "\n"
}

func upgradeFailure(t *testing.T, reason string) string {
	t.Helper()
	if reason == "" {
		return ""
	}
	return "\nsmall: 1 of 2 changes done\n\n 1. done     etcd snapshot, saved encrypted in the current folder\n 2. FAILED   Kubernetes v1.37.4, one component and one node at a time\n               " + reason + "\n\netcd snapshot saved in " + savedSnapshot(t, "small") + "\n"
}

func savedSnapshot(t *testing.T, name string) string {
	t.Helper()
	paths, err := filepath.Glob(name + "-*.snap.zst.age")
	if err != nil || len(paths) != 1 {
		t.Fatalf("snapshots %v, %v", paths, err)
	}
	path, err := filepath.Abs(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUpgradeSavesAnEncryptedSnapshotOnlyAfterAYes(t *testing.T) {
	p := newUpgradeProject(t)
	admin := classicAdmin(t)
	writeFile(t, filepath.Join(p.root, "autark8s.yaml"), "admins: { alice: { age_key: "+admin.recipient.String()+" } }\n")
	out, err := p.upgrade(t, interact.AsTerminal(strings.NewReader("n\n")))
	if err != nil || !slices.Equal(p.calls(t), []string{dryCall}) {
		t.Fatalf("%v, ran %v", err, p.calls(t))
	}
	folderHolds(t, ".")
	inOrder(t, out, "1. etcd snapshot, saved encrypted in the current folder", "create small-<time>.snap.zst.age", "2. Kubernetes .*after 1", "upgrade small to Kubernetes")
	out, err = p.upgrade(t, noTerminal(), "--apply")
	if err != nil || !slices.Equal(p.calls(t), []string{dryCall, "snapshot", upgradeCall}) {
		t.Fatalf("%v, ran %v", err, p.calls(t))
	}
	path := savedSnapshot(t, "small")
	contains(t, out, path, cp1)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	db, err := os.ReadFile(filepath.Join(p.answers, "db"))
	if err != nil || !bytes.Equal(openedWith(t, raw, admin.identity), db) {
		t.Fatalf("wrong snapshot: %v", err)
	}
}

func TestUpgradeStopsOnASnapshotFailure(t *testing.T) {
	p := newUpgradeProject(t)
	p.script(t, "snapshot", "exit 1\n")
	out, err := p.upgrade(t, noTerminal(), "--apply")
	if err == nil || !slices.Equal(p.calls(t), []string{dryCall, "snapshot"}) {
		t.Fatalf("%v, ran %v", err, p.calls(t))
	}
	contains(t, out+err.Error(), "no snapshot of small was taken", "autark8s cluster upgrade small", " 2. held     Kubernetes", ", by 1")
	folderHolds(t, ".")
}

func TestSyncTakesAFreshSnapshotAfterAFailure(t *testing.T) {
	p, fake := everythingProject(t)
	p.cluster().script(t, "snapshot", "echo "+held+" >&2; exit 1\n")
	trace, out, err := p.traced(t, "--apply")
	if err == nil || slices.Contains(p.calls(t), "upgrade:run") || slices.Contains(p.calls(t), "tofu:apply") {
		t.Fatalf("%v, ran %v", err, p.calls(t))
	}
	if strings.Contains(p.read(t, "kubernetes/ci/cluster-vars.yaml"), "stale") {
		t.Error("Files held")
	}
	if _, ok := zones(t, fake)["ci.infra.example.com"]; !ok {
		t.Error("DNS held")
	}
	contains(t, out, "no snapshot of ci was taken", "autark8s cluster sync ci", "Machines, by 2")
	if strings.Contains(trace, held) || strings.Contains(trace, p.answers) {
		t.Errorf("private text in trace")
	}
	inOrder(t, trace, "step snapshot: failed", "step kubernetes: held", "step dns: done", "step files: done", "step vms: held")
	folderHolds(t, ".")
	p.cluster().snapshotAnswer(t)
	out, err = p.sync(t, noTerminal(), "--apply")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, savedSnapshot(t, "ci"))
	if !slices.Equal(p.calls(t), []string{"tofu:init", "tofu:plan", "tofu:show", "upgrade:dry", "snapshot", "upgrade:run", "tofu:apply"}) {
		t.Fatal(p.calls(t))
	}
}

func TestSnapshotChecksBeforeTheUpgradeQuestion(t *testing.T) {
	t.Run("no recipient", func(t *testing.T) {
		p := behindAMinor(t)
		p.write(t, "autark8s.yaml", strings.TrimSuffix(p.read(t, "autark8s.yaml"), snapshotAdmin))
		out, err := p.asTerminal(t, "y")
		if err == nil || !strings.Contains(err.Error(), "no admin") || strings.Contains(out, "[y/N]") || slices.Contains(p.calls(t), "snapshot") {
			t.Fatalf("%v, ran %v", err, p.calls(t))
		}
	})
	t.Run("cannot write", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root can write a read-only folder")
		}
		p := newUpgradeProject(t)
		if err := os.Chmod(".", 0500); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(".", 0700)
		out, err := p.upgrade(t, interact.AsTerminal(strings.NewReader("y\n")))
		if err == nil || !strings.Contains(err.Error(), "snapshot") || strings.Contains(out, "[y/N]") || slices.Contains(p.calls(t), "snapshot") {
			t.Fatalf("%v, ran %v", err, p.calls(t))
		}
	})
}

func TestSyncTraceOmitsFailedSnapshotSourceReplies(t *testing.T) {
	p := behindAMinor(t)
	p.cluster().script(t, "dry", "touch "+p.answers+"/offline\n"+p.stubbed(t, "dry"))
	trace, out, err := p.traced(t, "--apply")
	if err == nil || !strings.Contains(out, "no control plane gave an answer") || !strings.Contains(out, held) {
		t.Fatalf("missing source failure: %v", err)
	}
	if strings.Contains(trace, held) {
		t.Error("the trace includes talosctl's error")
	}
	contains(t, trace, "step snapshot: failed", "step kubernetes: held")
}

func TestSyncWithOnlyAnUpgradeNamesTheWayOnFromEachFailure(t *testing.T) {
	for name, c := range map[string]struct {
		stop func(*testing.T, skewProject)
		end  string
	}{
		"leader lost after the preview": {func(t *testing.T, p skewProject) {
			u := p.cluster()
			u.noLeader(t, cp1, cp2, cp3)
			var later string
			for _, node := range []string{cp1, cp2, cp3} {
				file := "status-" + addresses[node]
				later += u.becomes(t, file, p.stubbed(t, file))
			}
			u.members(t, cp1, cp2, cp3)
			u.script(t, "dry", later+p.stubbed(t, "dry"))
		}, "To go on: fix what failed, then run `autark8s cluster sync ci` again. It lists only what is left.\n"},
		"partway through the upgrade": {func(t *testing.T, p skewProject) {
			p.cluster().replay(t, "upgrade", "interrupted-at-a-kubelet")
		}, wayOnCI},
	} {
		t.Run(name, func(t *testing.T) {
			p := newSkewProject(t, "v1.37.4")
			p.runs(t, "v1.36.8", cp1, cp2, cp3, wk1)
			c.stop(t, p)
			out, err := p.sync(t, noTerminal(), "--apply")
			if err == nil || !strings.HasSuffix(out, c.end) || strings.Contains(out, "--node ") {
				t.Fatalf("got %v, want the run to end with %q", err, c.end)
			}
			contains(t, out, "of 2 changes done")
		})
	}
}

func TestUpgradeNamesTheSavedSnapshotAgainWhenKubernetesFails(t *testing.T) {
	p := newUpgradeProject(t)
	p.replay(t, "upgrade", "interrupted-at-a-kubelet")
	out, err := p.upgrade(t, noTerminal(), "--apply")
	if err == nil {
		t.Fatal("the upgrade succeeded")
	}
	checkSnapshotReminder(t, out, "small")
}

func TestSyncNamesTheSavedSnapshotAgainOutsideTheFilesCount(t *testing.T) {
	p := behindAMinor(t)
	p.staleFile(t)
	p.cluster().replay(t, "upgrade", "interrupted-at-a-kubelet")
	out, err := p.sync(t, noTerminal(), "--apply")
	if err == nil {
		t.Fatal("the upgrade succeeded")
	}
	contains(t, out, " 3. Files: 1 written", " 3. done     Files: 1 written", wayOnCI)
	checkSnapshotReminder(t, out, "ci")
}

func checkSnapshotReminder(t *testing.T, out, cluster string) {
	t.Helper()
	path := savedSnapshot(t, cluster)
	before, end, failed := strings.Cut(out, "FAILED   Kubernetes")
	if !failed || strings.Count(before, path) != 1 || strings.Count(end, path) != 1 {
		t.Errorf("want the saved snapshot before the upgrade and again in the closing lines, got %d and %d mentions", strings.Count(before, path), strings.Count(end, path))
	}
}
