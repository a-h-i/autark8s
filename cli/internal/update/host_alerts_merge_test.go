// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

const hostRulesFile = "kubernetes/%s/configs/platform-monitoring/lgtm/hosts/host.yaml"

// hostAlertsMerge returns v0.2.0's merge of the hosts' alert rules.
func hostAlertsMerge(t *testing.T) update.Merge {
	t.Helper()
	for _, step := range update.Registered()["v0.2.0"].Steps {
		if m, ok := step.(update.Merge); ok && strings.ReplaceAll(m.Path, "<cluster>", "%s") == hostRulesFile {
			return m
		}
	}
	t.Fatal("v0.2.0 does not merge the hosts' alert rules")
	return update.Merge{}
}

// hostAlertsProject is a project made at v0.0.2 whose cluster a has the hosts' rules as v0.1.1 ships them.
func hostAlertsProject(t *testing.T) (string, update.Merge) {
	t.Helper()
	root := newProject(t, pinned, "a")
	autark8s(t, "--project", root, "cluster", "component", "add", "a", "app:lgtm")
	m := hostAlertsMerge(t)
	commitFiles(t, root, map[string]string{at(hostRulesFile, "a"): m.Bases["v0.0.1"]})
	return root, m
}

func hostMergeTo020(t *testing.T, root string, m update.Merge) (outcome, error) {
	t.Helper()
	return runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.2.0"), Snapshots: update.Snapshots{"v0.2.0": {Steps: []update.Step{m}}}, Apply: true})
}

func TestTheHostRulesOfAV011ProjectGainDriveSaturatedAndASecondRunChangesNothing(t *testing.T) {
	root, m := hostAlertsProject(t)
	if strings.Contains(read(t, root, at(hostRulesFile, "a")), "DriveSaturated") {
		t.Fatal("the project starts with the rule")
	}

	res, err := hostMergeTo020(t, root, m)
	if err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}
	if got := read(t, root, at(hostRulesFile, "a")); got != m.Theirs {
		t.Errorf("host.yaml is not the file v0.2.0 ships:\n%s", got)
	}

	head := git(t, root, "rev-parse", "HEAD")
	if _, err := runUpdate(t, root, update.Options{Releases: releases("v0.2.0"), Snapshots: update.Snapshots{"v0.2.0": {Steps: []update.Step{m}}}, Apply: true}); err != nil {
		t.Fatal(err)
	}
	if got := git(t, root, "status", "--porcelain"); got != "" || git(t, root, "rev-parse", "HEAD") != head {
		t.Errorf("a second run changed the project:\n%s", got)
	}
}

func TestAnAlertAddedToTheHostRulesIsKeptAndDriveSaturatedComesIn(t *testing.T) {
	root, m := hostAlertsProject(t)
	own := "        - alert: AdoptersOwnAlert\n          expr: vector(1)\n"
	commitFiles(t, root, map[string]string{at(hostRulesFile, "a"): m.Bases["v0.0.1"] + own})

	res, err := hostMergeTo020(t, root, m)
	if err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}
	if got := read(t, root, at(hostRulesFile, "a")); got != m.Theirs+own {
		t.Errorf("host.yaml:\n%s", got)
	}
}

func TestAnEditedThresholdOfAnotherHostRuleIsKeptAndDriveSaturatedComesIn(t *testing.T) {
	root, m := hostAlertsProject(t)
	ours := replaceOnce(t, m.Bases["v0.0.1"], "< 0.15", "< 0.25")
	commitFiles(t, root, map[string]string{at(hostRulesFile, "a"): ours})

	res, err := hostMergeTo020(t, root, m)
	if err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}
	if got := read(t, root, at(hostRulesFile, "a")); got != replaceOnce(t, m.Theirs, "< 0.15", "< 0.25") {
		t.Errorf("host.yaml:\n%s", got)
	}
}

func TestAnEditNextToWhereTheRuleGoesStopsTheUpdateWithGitsMarkers(t *testing.T) {
	root, m := hostAlertsProject(t)
	ours := replaceOnce(t, m.Bases["v0.0.1"], "        - alert: HostOutOfMemory\n", "        - alert: HostOutOfMemory # ours\n")
	commitFiles(t, root, map[string]string{at(hostRulesFile, "a"): ours})

	res, err := hostMergeTo020(t, root, m)

	if !errors.Is(err, update.ErrStopped) {
		t.Fatalf("error %v, want the stop\n%s", err, res.out)
	}
	if want := "  " + at(hostRulesFile, "a") + ": conflict\n"; !strings.Contains(res.out, want) {
		t.Errorf("the stop does not say %q:\n%s", want, res.out)
	}
	if got := read(t, root, at(hostRulesFile, "a")); !strings.Contains(got, "<<<<<<< ours\n") || !strings.Contains(got, "HostOutOfMemory # ours") {
		t.Errorf("the file has no markers around the edit:\n%s", got)
	}
}

func TestTheHostRulesV020CarriesAreTheStartersAnAddedLgtmClusterGets(t *testing.T) {
	root := newProject(t, pinned, "a")
	autark8s(t, "--project", root, "cluster", "component", "add", "a", "app:lgtm")

	if got := read(t, root, at(hostRulesFile, "a")); got != hostAlertsMerge(t).Theirs {
		t.Errorf("the starter's host.yaml is not the file v0.2.0's snapshot carries:\n%s", got)
	}
}
