// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ingest

import (
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Scenario 4: the project or the cluster is not ready to send.
func TestASignalAddedBeforeTheClusterCanSendIsKept(t *testing.T) {
	t.Parallel()
	project := newIngestProject(t, []string{"mon", "ci"})
	for name, c := range map[string]struct {
		given func(*testing.T, ingestProject)
		// said is what the command says, and synced what the sync after it does.
		said, synced []string
		ready        func(*testing.T, ingestProject)
	}{
		"no ingest": {
			func(t *testing.T, p ingestProject) { p.givenCredential(t, "ci") },
			[]string{"ci runs no Alloy", "autark8s observability set"}, nil,
			func(t *testing.T, p ingestProject) {
				p.must(t, "observability", "set", "--cluster", "mon", "--apply")
				p.syncs(t, "ci")
			},
		},
		"no credential": {
			func(t *testing.T, p ingestProject) {
				p.must(t, "observability", "set", "--url", ingestOutside, "--apply")
			},
			nil, []string{"ci runs no Alloy", project.credential("ci"), "autark8s secret new --k8s-secret alloy/alloy-ingest"},
			func(t *testing.T, p ingestProject) {
				p.givenCredential(t, "ci")
				p.must(t, "cluster", "sync", "ci", "--files-only")
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := project.copied(t)
			c.given(t, p)
			p.listByHand(t, "ci", []any{"metrics"})
			saysAll(t, p.must(t, "cluster", "signal", "add", "ci", "logs", "--apply"), c.said...)
			saysAll(t, p.syncs(t, "ci"), c.synced...)
			p.lists(t, "ci", "metrics", "logs")
			p.runs(t, "ci", noAlloy)
			c.ready(t, p)
			p.lists(t, "ci", "metrics", "logs")
			p.runs(t, "ci", remoteSending("metrics", "logs"))
		})
	}
}

// givenCredential makes the cluster's credential file.
func (p ingestProject) givenCredential(t *testing.T, cluster string) {
	t.Helper()
	p.must(t, "secret", "new", "--k8s-secret", "alloy/alloy-ingest", p.credential(cluster), "username", "password")
	p.fill(t, p.credential(cluster), `["stringData"]["username"]`, `["stringData"]["password"]`)
}

// Scenario 6: infra:alloy:traces names the command.
func TestTheTracesComponentNamesTheSignalCommand(t *testing.T) {
	t.Parallel()
	p := newIngestProject(t, []string{"ci"})
	p.unchanged(t, func() {
		out, err := p.says(t, neverAsked{t}, "cluster", "component", "add", "ci", "infra:alloy:traces")
		if err == nil || !strings.Contains(out, "`autark8s cluster signal add ci traces`") {
			t.Errorf("%v: %s", err, out)
		}
	})
}

// Scenario 7: I see what each cluster sends, and why one sends nothing.
func TestSignalListShowsWhatEachClusterSendsAndWhyNot(t *testing.T) {
	t.Parallel()
	p := newIngestProject(t, []string{"byhand", "empty", "lacks", "missing", "sends"}, "sends")
	p.must(t, "observability", "set", "--url", ingestOutside, "--apply")
	p.listByHand(t, "sends", []any{"logs", "metrics"})
	p.listByHand(t, "empty", []any{})
	p.listByHand(t, "missing", nil)
	p.listsAlloy(t, "byhand")
	rows := []string{
		"byhand: its own files decide: " + p.own("byhand") + " lists Alloy itself\n",
		"empty: none, as stated: its list is empty\n",
		"lacks: metrics, logs, audit: none is sent without its credential, " + p.credential("lacks") + "\n",
		"missing: none: it states no signals\n",
		"sends: metrics, logs\n",
	}
	p.unchanged(t, func() {
		if out := p.must(t, "cluster", "signal", "list"); out != strings.Join(rows, "") {
			t.Errorf("shows:\n%s\nwant:\n%s", out, strings.Join(rows, ""))
		}
		for _, row := range rows {
			cluster, _, _ := strings.Cut(row, ":")
			if out := p.must(t, "cluster", "signal", "list", cluster); out != row {
				t.Errorf("shows %q for %s, want %q", out, cluster, row)
			}
		}
		if out, err := p.says(t, noTerminal(), "cluster", "signal", "list", "nowhere"); err == nil || !strings.Contains(out, "nowhere") {
			t.Errorf("a cluster that does not exist: %v, %s", err, out)
		}
	})
}

func TestAMisspeltSectionOfTheSettingsRefusesWhatReadsTheIngest(t *testing.T) {
	t.Parallel()
	p := newSendingProject(t)
	p.edit(t, "autark8s.yaml", func(file map[string]any) { file["certficates"] = map[string]any{} })
	want := "autark8s.yaml:\n  - at '': additional properties 'certficates' not allowed"
	for _, args := range [][]string{
		{"signal", "add", "ci", "traces", "--apply"},
		{"signal", "remove", "ci", "logs", "--apply"},
		{"signal", "list"},
		{"component", "add", "ci", "app:radar"},
	} {
		p.unchanged(t, func() {
			if out, err := p.says(t, noTerminal(), append([]string{"cluster"}, args...)...); err == nil || err.Error() != want {
				t.Errorf("%v: got %v, want %s\n%s", args, err, want, out)
			}
		})
	}
}

// A fault in a section the signals' files are made from refuses the change; one in another section is warned of.
func TestASignalChangeJudgesTheSectionsItsFilesAreMadeFrom(t *testing.T) {
	t.Parallel()
	project := newSendingProject(t)
	add := []string{"cluster", "signal", "add", "ci", "traces", "--apply"}
	p := project.copied(t)
	p.edit(t, "autark8s.yaml", func(file map[string]any) { file["trust"] = map[string]any{"rots": []any{}} })
	p.unchanged(t, func() {
		if out, err := p.says(t, noTerminal(), add...); err == nil || !strings.Contains(err.Error(), "'rots' not allowed") {
			t.Errorf("a misspelt trust.roots: %v\n%s", err, out)
		}
	})
	p = project.copied(t)
	p.edit(t, "autark8s.yaml", func(file map[string]any) { file["state"] = map[string]any{"defalt": map[string]any{}} })
	saysAll(t, p.must(t, add...), "warning: this command does not use what is wrong in autark8s.yaml")
	p.lists(t, "ci", "metrics", "logs", "audit", "traces")
}

func TestASignalRemovalListsTheChangeBeforeItsPreviewRefuses(t *testing.T) {
	t.Parallel()
	p := newSendingProject(t)
	p.hasOwnTracesFilter(t, "ci")
	p.unchanged(t, func() {
		out, err := p.says(t, neverAsked{t}, "cluster", "signal", "remove", "ci", "traces")
		const list = "\nci: 1 change\n\n 1. Topology: what ci sends, in topology/clusters/ci.yaml\n" +
			"      metrics, logs, audit, traces -> metrics, logs, audit\n\n"
		if err == nil || !strings.Contains(err.Error(), ownTracesFilter) ||
			!strings.HasSuffix(out, list+"No planned changes were applied.\n"+err.Error()) {
			t.Fatalf("got %v, printed:\n%s", err, out)
		}
		t.Log(out)
	})
}

func TestSignalListSaysOnceThatNoIngestMeansNothingIsSent(t *testing.T) {
	t.Parallel()
	p := newIngestProject(t, []string{"ci", "empty", "missing"})
	p.listByHand(t, "empty", []any{})
	p.listByHand(t, "missing", nil)
	want := "ci: metrics, logs, audit\n" +
		"empty: none, as stated: its list is empty\n" +
		"missing: none: it states no signals\n" +
		"nothing is sent: the project states no ingest: state one with `autark8s observability set`\n"
	p.unchanged(t, func() {
		if out := p.must(t, "cluster", "signal", "list"); out != want {
			t.Errorf("shows:\n%s\nwant:\n%s", out, want)
		}
	})
}

// Scenario 9: a hand edit still does the same.
func TestAHandEditOfTheSignalsGivesTheFilesTheCommandGives(t *testing.T) {
	t.Parallel()
	project := newSendingProject(t)
	for name, c := range map[string]struct {
		args []string
		list []any
		runs []string
	}{
		"add":             {[]string{"add", "ci", "traces"}, []any{"metrics", "logs", "audit", "traces"}, remoteSending("metrics", "logs", "audit", "traces")},
		"remove":          {[]string{"remove", "ci", "audit"}, []any{"metrics", "logs"}, remoteSending("metrics", "logs")},
		"remove the last": {[]string{"remove", "ci", "metrics", "logs", "audit"}, []any{}, noAlloy},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			command, byHand := project.copied(t), project.copied(t)
			command.must(t, append(append([]string{"cluster", "signal"}, c.args...), "--apply")...)
			command.syncs(t, "ci")
			byHand.listByHand(t, "ci", c.list)
			command.runs(t, "ci", c.runs)
			byHand.runs(t, "ci", c.runs)
			if !maps.Equal(command.applied(t), byHand.applied(t)) {
				t.Error("Flux applies one thing after the command, and another after the hand edit")
			}
		})
	}
}

// applied is what is under kubernetes/, by its path in the project.
func (p ingestProject) applied(t *testing.T) map[string]string {
	t.Helper()
	files := p.writtenFiles(t)
	maps.DeleteFunc(files, func(path, _ string) bool { return !strings.HasPrefix(path, "kubernetes"+string(os.PathSeparator)) })
	return files
}

func TestASignalNamedTwiceOrNotListedIsSaidAndPasses(t *testing.T) {
	t.Parallel()
	p := newSendingProject(t)
	saysAll(t, p.must(t, "cluster", "signal", "add", "ci", "metrics", "traces", "traces", "--apply"), "ci lists metrics already")
	p.lists(t, "ci", "metrics", "logs", "audit", "traces")
	saysAll(t, p.must(t, "cluster", "signal", "remove", "ci", "logs", "--apply"), "remove logs from telemetry.signals")
	p.unchanged(t, func() {
		saysAll(t, p.must(t, "cluster", "signal", "remove", "ci", "logs", "--apply"), "ci does not list logs", "nothing changed")
	})
}

// Scenario 8: the topology file is replaced whole, so a write that fails leaves the old one, and it keeps its permissions.
func TestASignalChangeReplacesTheTopologyFileWhole(t *testing.T) {
	t.Parallel()
	p := newIngestProject(t, []string{"ci"})
	file := filepath.Join(p.root, "topology/clusters/ci.yaml")
	if err := os.Chmod(file, 0o640); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	p.must(t, "cluster", "signal", "remove", "ci", "audit", "--apply")
	if held, err := io.ReadAll(old); err != nil || string(held) != string(before) {
		t.Errorf("the old file was written to: %v\n%s", err, held)
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("%v, %v; want the file's own permissions", info, err)
	}
	p.lists(t, "ci", "metrics", "logs")
}

// Scenario 8: a topology file that is a link stays one, and the file it points to gets the change.
func TestASignalChangeGoesToTheFileALinkedTopologyFilePointsTo(t *testing.T) {
	t.Parallel()
	p := newIngestProject(t, []string{"ci"})
	link := filepath.Join(p.root, "topology/clusters/ci.yaml")
	target := filepath.Join(p.root, "ci-shared.yaml")
	if err := os.Rename(link, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../ci-shared.yaml", link); err != nil {
		t.Fatal(err)
	}
	p.must(t, "cluster", "signal", "remove", "ci", "audit", "--apply")
	if to, err := os.Readlink(link); err != nil || to != "../../ci-shared.yaml" {
		t.Errorf("the topology file links to %q, %v", to, err)
	}
	p.lists(t, "ci", "metrics", "logs")
}

func TestASignalChangeRefusesAMisspeltDataDiskAndPlansNoRemoval(t *testing.T) {
	t.Parallel()
	p := newIngestProject(t, []string{"ci"})
	p.edit(t, topology("ci"), func(c map[string]any) {
		pool := c["node_pools"].(map[string]any)["controlplane"].(map[string]any)
		node := pool["nodes"].(map[string]any)["ci-cp-1"].(map[string]any)
		node["data_disk"] = map[string]any{"data": map[string]any{"gib": 10}}
	})
	const refusal = "topology/clusters/ci.yaml:\n  - at '/node_pools/controlplane/nodes/ci-cp-1': additional properties 'data_disk' not allowed"
	for _, args := range [][]string{{"add", "ci", "traces"}, {"remove", "ci", "logs"}} {
		p.unchanged(t, func() {
			if out, err := p.says(t, neverAsked{t}, append([]string{"cluster", "signal"}, args...)...); err == nil || out != refusal {
				t.Errorf("%s: %v, printed:\n%s\nwant:\n%s", args[0], err, out, refusal)
			}
		})
	}
}

func TestASyncWhoseFilesCannotFollowChangesNothing(t *testing.T) {
	t.Parallel()
	p := newSendingProject(t)
	writeFile(t, p.path("kubernetes/settings/kustomization.yaml"), "kind: Kustomization\nresources: bad\n")
	p.must(t, "cluster", "signal", "add", "ci", "traces", "--apply")
	p.unchanged(t, func() {
		if out, err := p.says(t, noTerminal(), "cluster", "sync", "ci", "--files-only"); err == nil || !strings.Contains(err.Error(), "kubernetes/settings/kustomization.yaml") {
			t.Errorf("%v\n%s", err, out)
		}
	})
}

func TestASyncNamesWhatGoesWithAlloyBeforeItAsks(t *testing.T) {
	t.Parallel()
	p := newSendingProject(t)
	p.must(t, "cluster", "signal", "remove", "ci", "metrics", "logs", "audit", "--apply")
	_, before := p.agree(t, question, "cluster", "sync", "ci")
	saysAll(t, before, "this removes Alloy from ci: it sends nothing, and its alert rules are no longer synced\n")
}

// It stays serial: it changes PATH.
func TestASignalChangeWritesTheTopologyFileAloneAndRunsNoTool(t *testing.T) {
	p := newSendingProject(t)
	p.edit(t, "autark8s.yaml", func(s map[string]any) {
		dns := s["dns"].(map[string]any)
		dns["providers"] = map[string]any{"public": map[string]any{"driver": "recorded", "credentials": "dns/public.sops.yaml"}}
		dns["infra"].(map[string]any)["provider"] = "public"
	})
	ran := filepath.Join(t.TempDir(), "ran")
	for _, tool := range []string{"sops", "tofu", "autark8s-dns-recorded"} {
		stubTool(t, tool, "#!/bin/sh\necho "+tool+" >>"+ran+"\nexit 1\n")
	}
	for _, c := range []struct{ change, signal, list string }{
		{"add", "traces", "add traces to telemetry.signals"},
		{"remove", "audit", "remove audit from telemetry.signals"},
	} {
		before := projectTree(t, p.root)
		out, err := p.says(t, yes(), "cluster", "signal", c.change, "ci", c.signal)
		want := "\nci: 1 change\n\n 1. Signals sent by ci\n      update topology/clusters/ci.yaml\n      " + c.list + "\n\n" +
			"make this change to ci? [y/N] changed topology/clusters/ci.yaml\n" +
			"next: `autark8s cluster sync ci`\nnext: commit and push\n"
		if err != nil || out != want {
			t.Errorf("%s: %v, says:\n%s\nwant:\n%s", c.change, err, out, want)
		}
		after := projectTree(t, p.root)
		if before[p.path(topology("ci"))] == after[p.path(topology("ci"))] {
			t.Errorf("%s: the topology file is as it was", c.change)
		}
		delete(before, p.path(topology("ci")))
		delete(after, p.path(topology("ci")))
		if !maps.Equal(before, after) {
			t.Errorf("%s: a file beside the topology file changed", c.change)
		}
	}
	if raw, err := os.ReadFile(ran); err == nil {
		t.Errorf("ran %s", raw)
	}
	if out, err := p.says(t, noTerminal(), "cluster", "sync", "ci", "--files-only"); err == nil {
		t.Errorf("a sync runs none of the tools either:\n%s", out)
	}
	if _, err := os.Stat(ran); err != nil {
		t.Errorf("a sync runs none of the tools either: %v", err)
	}
}

// writtenFiles is what the project's files hold, by their path in it, without git's own and the edited autark8s.yaml.
func (p ingestProject) writtenFiles(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{}
	for path, content := range projectTree(t, p.root) {
		rel, err := filepath.Rel(p.root, path)
		if err != nil {
			t.Fatal(err)
		}
		if rel != "autark8s.yaml" && rel != ".git" && !strings.HasPrefix(rel, ".git/") {
			files[rel] = content
		}
	}
	return files
}
