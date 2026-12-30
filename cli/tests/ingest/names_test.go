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
	p := newIngestProject(t, []string{"ci", "prod"})
	p.replaceFile(t, "topology/clusters/prod.yaml", "name: prod", "name: other")
	writeFile(t, p.path("topology/clusters/Ci.yaml"), "name: Ci\n")
	writeFile(t, p.path("topology/clusters/bad\nline.yaml"), "name: x\n")
	want := "Ci: broken\n" +
		`"bad\nline": broken` + "\n" +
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

func TestAddLGTMRefusesAWrongNameInAnyClusterBeforeItsFirstWrite(t *testing.T) {
	p := newIngestProject(t, []string{"ci", "mon"})
	p.hasIngest(t, map[string]any{"cluster": "mon"})
	p.replaceFile(t, "topology/clusters/ci.yaml", "name: ci", "name: other")
	p.unchanged(t, func() {
		_, err := p.says(t, noTerminal(), "cluster", "component", "add", "mon", "app:lgtm")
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
