// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ingest

import (
	"os"
	"strings"
	"testing"
)

const nameGrammar = "lower-case letters, digits and dashes, starting with a letter"

func TestSignalListShowsAWrongNameAsABrokenRow(t *testing.T) {
	t.Parallel()
	p := newIngestProject(t, []string{"ci", "prod"})
	p.replaceFile(t, "topology/clusters/prod.yaml", "name: prod", "name: other")
	writeFile(t, p.path("topology/clusters/Ci.yaml"), "name: Ci\n")
	writeFile(t, p.path("topology/clusters/bad\nline.yaml"), "name: x\n")
	want := "Ci: broken\n" +
		"bad?line: broken\n" +
		"ci: metrics, logs, audit\n" +
		"prod: broken\n" +
		"nothing is sent: the project states no ingest: state one with `autark8s observability set`\n" +
		"\nBroken clusters:\n" +
		"\"Ci\" is not a cluster's name: " + nameGrammar + "\n" +
		`"bad\nline" is not a cluster's name: ` + nameGrammar + "\n" +
		"topology/clusters/prod.yaml: name is other, but the file is prod.yaml: correct the one that is wrong\n"
	p.unchanged(t, func() {
		if out := p.must(t, "cluster", "signal", "list"); out != want {
			t.Errorf("shows:\n%s\nwant:\n%s", out, want)
		}
		refused := "\"Ci\" is not a cluster's name: " + nameGrammar
		if out, err := p.says(t, noTerminal(), "cluster", "signal", "list", "Ci"); err == nil || err.Error() != refused || strings.Contains(out, "broken") {
			t.Errorf("by name: %v, %q", err, out)
		}
	})
}

// Every cluster's file is read, and every reason to stop is listed.
func TestObservabilitySetListsAWrongNameBesideTheOtherReasons(t *testing.T) {
	t.Parallel()
	p := newIngestProject(t, []string{"ci", "mon"})
	p.replaceFile(t, "topology/clusters/ci.yaml", "name: ci", "name: other")
	p.replaceFile(t, "topology/clusters/mon.yaml", "name: mon", "name: mon\nmax_pods: 0")
	p.unchanged(t, func() {
		_, err := p.says(t, noTerminal(), "observability", "set", "--url", ingestOutside, "--apply")
		const wrong = "topology/clusters/ci.yaml: name is other, but the file is ci.yaml: correct the one that is wrong\n"
		if err == nil || !strings.HasPrefix(err.Error(), wrong) || !strings.Contains(err.Error(), "topology/clusters/mon.yaml:\n  - at '/max_pods'") || !strings.HasSuffix(err.Error(), "\nnothing changed") {
			t.Errorf("got %v", err)
		}
	})
}

func TestObservabilityRefusesAnUnknownSectionAndChangesNothing(t *testing.T) {
	t.Parallel()
	p := newSendingProject(t)
	p.edit(t, "autark8s.yaml", func(c map[string]any) { c["admns"] = map[string]any{} })
	for _, args := range [][]string{{"unset"}, {"set", "--url", ingestOutside}} {
		p.unchanged(t, func() {
			out, err := p.says(t, noTerminal(), append(append([]string{"observability"}, args...), "--apply")...)
			if err == nil || !strings.Contains(err.Error(), "additional properties 'admns' not allowed") {
				t.Errorf("%v: got %v\n%s", args, err, out)
			}
		})
	}
}

// The driver is not installed, so asking it is an error of its own.
func TestObservabilityJudgesEveryClusterBeforeItAsksADNSDriver(t *testing.T) {
	t.Parallel()
	p := newSendingProject(t)
	p.edit(t, "autark8s.yaml", func(c map[string]any) {
		dns := c["dns"].(map[string]any)
		dns["providers"] = map[string]any{"public": map[string]any{"driver": "absent", "credentials": "dns/public.sops.yaml"}}
		dns["infra"].(map[string]any)["provider"] = "public"
	})
	unset := []string{"observability", "unset", "--apply"}
	if _, err := p.says(t, noTerminal(), unset...); err == nil || !strings.Contains(err.Error(), "autark8s-dns-absent") {
		t.Fatalf("without a fault it does not ask the driver: %v", err)
	}
	p.replaceFile(t, "topology/clusters/mon.yaml", "name: mon", "name: mon\nmax_pods: 0")
	p.unchanged(t, func() {
		_, err := p.says(t, noTerminal(), unset...)
		if err == nil || !strings.Contains(err.Error(), "at '/max_pods'") || strings.Contains(err.Error(), "autark8s-dns-absent") {
			t.Errorf("got %v, want the fault in mon alone", err)
		}
	})
}

func TestTheIngestsSyncRefusesAWrongNameInAnyClusterBeforeItsFirstWrite(t *testing.T) {
	t.Parallel()
	p := newIngestProject(t, []string{"ci", "mon"})
	p.hasIngest(t, map[string]any{"cluster": "mon"})
	p.replaceFile(t, "topology/clusters/ci.yaml", "name: ci", "name: other")
	p.unchanged(t, func() {
		_, err := p.says(t, noTerminal(), "cluster", "sync", "mon", "--files-only")
		if want := "topology/clusters/ci.yaml: name is other, but the file is ci.yaml: correct the one that is wrong"; err == nil || err.Error() != want {
			t.Errorf("got %v, want %s", err, want)
		}
	})
}

func (p ingestProject) replaceFile(t *testing.T, rel, old, new string) {
	t.Helper()
	raw, err := os.ReadFile(p.path(rel))
	if err != nil || !strings.Contains(string(raw), old) {
		t.Fatalf("%s does not hold %q: %v", rel, old, err)
	}
	writeFile(t, p.path(rel), strings.Replace(string(raw), old, new, 1))
}
