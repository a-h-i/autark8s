// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
)

// withADataDiskGone is the project with every kind of change, whose plan also makes a worker and deletes another's data disk.
func withADataDiskGone(t *testing.T) skewProject {
	t.Helper()
	p, _ := everythingProject(t)
	p.topology(t, "v1.37.4", cp1, cp2, cp3, wk1, wk2)
	p.staleFile(t)
	inVM := `module.host["h6"].module.vm[%q].`
	changes := append(added(wk2), patched(wk1),
		vmChange(wk2, "create"),
		planned{address: fmt.Sprintf(inVM, wk1) + `libvirt_volume.data["fast"]`, typ: "libvirt_volume", name: "data", index: "fast", actions: []string{"delete"}})
	p.plans(t, changes...)
	return p
}

// Scenario 1, and 2 for a disk: the list and one question, and today's warning between them.
func TestSyncListsWhatItWillDoAndAsksOnce(t *testing.T) {
	p := withADataDiskGone(t)
	out, err := p.asTerminal(t, "y")
	if err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	contains(t, out, strings.Join([]string{
		"",
		"ci: 5 changes",
		"",
		" 1. etcd snapshot, saved encrypted in the current folder",
		"      create ci-<time>.snap.zst.age",
		" 2. Kubernetes v1.36.8 -> v1.37.4, one component and one node at a time    after 1",
		" 3. DNS",
		"      zone ci.infra.example.com made and delegated",
		"      write api.ci.infra.example.com A 203.0.113.6",
		" 4. Files: 1 written",
		" 5. Machines                                                               after 2, 3",
		"      make small-worker-2 on h6",
		"      change the config of small-worker-1",
		"      DELETE small-worker-1's data disk `fast` on h6",
		"",
		"What needs a step that fails is held, and the rest goes on.",
		"",
		"waiting for talosctl's dry run, which pulls the images of Kubernetes v1.37.4 to every node of ci",
		"this deletes volumes of ci:",
		"    small-worker-1's data disk `fast` on h6",
		"  make sure no valuable data is left on these disks before you apply",
		upgradeAndMake,
	}, "\n"))
	showsNoTool(t, out)
	if n := strings.Count(out, "[y/N]"); n != 1 {
		t.Errorf("asks %d questions:\n%s", n, out)
	}
	if calls := p.calls(t); !slices.Equal(calls, []string{"tofu:init", "tofu:plan", "tofu:show", "upgrade:dry", "snapshot", "upgrade:run", "tofu:apply"}) {
		t.Errorf("ran %v", calls)
	}
}

// Scenario 3: a change sync has no words for is a line under Machines.
func TestSyncNamesAChangeOfTheProjectsOwnResource(t *testing.T) {
	p := newSyncProject(t, noDisk)
	p.answer(t, "plan", "2")
	p.answer(t, "plan.json", `{"format_version":"1.2","resource_changes":[
{"address":"hcloud_firewall.mine[\"a\"]","mode":"managed","type":"hcloud_firewall","name":"mine","index":"a","change":{"actions":["delete","create"]}},
{"address":"module.own.hcloud_server.box","mode":"managed","type":"hcloud_server","name":"box","change":{"actions":["update"]}}]}`)
	out, err := p.sync(t, noTerminal())
	if err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	contains(t, out, " 1. Machines\n      change module.own.hcloud_server.box\n      DELETE hcloud_firewall.mine[\"a\"], and make it again\n\n")
}

// Scenario 4: --verbose adds tool output around the same list.
func TestVerboseShowsOpenTofuBeforeTheListAndTalosAfterIt(t *testing.T) {
	quiet, err := withADataDiskGone(t).asTerminal(t, "n")
	if err != nil {
		t.Fatalf("%v:\n%s", err, quiet)
	}
	p := withADataDiskGone(t)
	out, err := p.sync(t, interact.AsTerminal(strings.NewReader("n\n")), "--verbose")
	if err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	const start = "\nci: 5 changes\n"
	const preview = "waiting for talosctl's dry run"
	above, rest, listed := strings.Cut(out, start)
	list, after, previewed := strings.Cut(rest, preview)
	if !listed || !previewed {
		t.Fatalf("the list does not precede the dry run:\n%s", out)
	}
	contains(t, above, "THE PLAN\n", "would change kubernetes/ci/cluster-vars.yaml\n", "dns: would make the zone ci.infra.example.com at main\n")
	const warning = "this deletes volumes of ci:"
	toolOutput, warnings, warned := strings.Cut(after, warning)
	if !warned || strings.Contains(above+list+warnings, "skipped in dry-run") {
		t.Errorf("the tool output is not between the list and the warnings:\n%s", out)
	}
	contains(t, toolOutput, "skipped in dry-run")
	_, quietRest, quietListed := strings.Cut(quiet, start)
	quietList, quietAfter, quietPreviewed := strings.Cut(quietRest, preview)
	_, quietWarnings, quietWarned := strings.Cut(quietAfter, warning)
	if !quietListed || !quietPreviewed || !quietWarned || list != quietList || warnings != quietWarnings {
		t.Errorf("the list or warnings differ:\n%s\nwithout --verbose:\n%s", out, quiet)
	}
}

// Scenario 5: what a failed tool said is shown without --verbose.
func TestSyncShowsWhatAFailedToolPrinted(t *testing.T) {
	t.Run("OpenTofu's plan", func(t *testing.T) {
		p := newSyncProject(t, noDisk)
		p.answer(t, "plan", "1")
		p.answer(t, "stderr", "Error: it can't be reached\n")
		out, err := p.sync(t, interact.AsTerminal(strings.NewReader("y\n")))
		if err == nil || strings.Contains(out, "[y/N]") || slices.Contains(p.calls(t), "tofu:apply") {
			t.Errorf("it went on: %v:\n%s", err, out)
		}
		contains(t, out, "THE PLAN\nError: it can't be reached\n")
	})
	t.Run("talosctl's dry run", func(t *testing.T) {
		p := behindAMinor(t)
		p.cluster().script(t, "dry", "echo the first line; echo the reason >&2; echo the last line; exit 1\n")
		files := p.files(t)
		out, err := p.asTerminal(t, "y")
		if err == nil || strings.Contains(out, "[y/N]") {
			t.Errorf("it went on: %v:\n%s", err, out)
		}
		contains(t, out, "the first line\n", "the reason\n", "the last line\n")
		p.untouched(t, files, true)
	})
	t.Run("a dry run without a step that sync knows", func(t *testing.T) {
		p := behindAMinor(t)
		p.cluster().script(t, "dry", "echo something else\n")
		out, err := p.asTerminal(t, "y")
		if err == nil {
			t.Error("it passed")
		}
		contains(t, out, "something else\n")
	})
}

func TestEveryDNSDeleteHasALineWithoutVerbose(t *testing.T) {
	p, fake := newDNSProject(t)
	dnstest.Capabilities(t, "fake", "zones")
	if out, err := p.sync(t, noTerminal(), "--apply"); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	for _, set := range []*adiv1.RecordSet{
		{Name: "old.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"198.51.100.7"}},
		{Name: "_autark8s-a-old.ci.infra.example.com", Type: "TXT", Ttl: 300, Values: []string{"heritage=autark8s,cluster=ci"}},
	} {
		fake.Put(t, "ci.infra.example.com", set)
	}
	out, err := p.sync(t, noTerminal())
	if err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	contains(t, out, "ci: 1 change\n\n 1. DNS\n      DELETE old.ci.infra.example.com A 198.51.100.7 from ci.infra.example.com at main\n\n")
	if strings.Contains(out, "dns: would ") {
		t.Errorf("it is told twice:\n%s", out)
	}
}

func TestVerboseGoesWithNeitherCheckNorFilesOnly(t *testing.T) {
	p := newSyncProject(t, noDisk)
	for _, flag := range []string{"--check", "--files-only"} {
		out, err := p.sync(t, noTerminal(), flag, "--verbose")
		if err == nil || !strings.Contains(err.Error(), "none of the others can be") || len(p.allCalls(t)) > 0 {
			t.Errorf("%s: %v:\n%s", flag, err, out)
		}
	}
}
