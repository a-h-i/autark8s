// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"maps"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/entail"
)

func TestRemoveWithoutApplyWritesNothing(t *testing.T) {
	p := newRemoveProject(t)
	p.writesAtOther(t, "apps.example.org")
	before := projectTree(t, p.root)
	for _, c := range []struct{ args, shown []string }{
		{[]string{"cluster", "dns", "remove", "ci", "apps.example.org"}, []string{
			"dns.app_zones in " + writerCluster + ": apps.example.org removed",
			"dns.writers.other in " + writerCluster + ": " + otherIdentity + " removed: ci writes no other zone at other",
		}},
		{[]string{"cluster", "dns", "writer", "remove", "ci", "other"}, []string{
			otherWriterFile + ": removed",
			"dns.writers.other in " + writerCluster + ": " + otherIdentity + " removed",
		}},
		{[]string{"dns", "zone", "remove", "www.example.org"}, []string{"would remove"}},
	} {
		contains(t, p.remove(t, c.args...), c.shown...)
		if !maps.Equal(before, projectTree(t, p.root)) {
			t.Errorf("%v changed the project", c.args)
		}
	}
}

func TestRemoveOfWhatIsNotThereChangesNothing(t *testing.T) {
	p := newRemoveProject(t)
	p.synced(t)
	before := projectTree(t, p.root)
	for said, args := range map[string][]string{
		"ci does not name apps.example.org in dns.app_zones": {"cluster", "dns", "remove", "ci", "apps.example.org", "--apply"},
		"ci has no writer for other":                         {"cluster", "dns", "writer", "remove", "ci", "other", "--apply"},
		"autark8s.yaml does not state gone.example.org":      {"dns", "zone", "remove", "gone.example.org", "--apply"},
	} {
		out := p.remove(t, args...)
		contains(t, out, said, "nothing changed")
		if strings.Contains(out, "removed") || strings.Contains(out, "stays at") {
			t.Errorf("%v names a change:\n%s", args, out)
		}
		if !maps.Equal(before, projectTree(t, p.root)) {
			t.Errorf("%v changed the project", args)
		}
	}
}

func TestClusterDNSRemoveNamesWhatStaysAtTheProvider(t *testing.T) {
	p := newRemoveProject(t)
	p.hasWriterAtMain(t)
	p.mustZoneAdd(t, noTerminal(), "ci", "apps.example.org", "--credentials", p.credentialsFile(t), "--apply")
	for zone, left := range map[string]string{
		"dev.example.com":  "stays at main: the zone dev.example.com, its delegation from example.com, the records marked " + entail.Owner("ci", "main") + ", the grant to " + writerIdentity + ". ",
		"apps.example.org": "stays at other: the zone apps.example.org, the records marked " + entail.Owner("ci", "other") + ". ",
	} {
		contains(t, p.remove(t, "cluster", "dns", "remove", "ci", zone), left)
	}
}

func TestWriterRemoveRefusesAProviderThatNothingHas(t *testing.T) {
	p := newRemoveProject(t)
	_, err := runIn(t, noTerminal(), "--project", p.root, "cluster", "dns", "writer", "remove", "ci", "gpc", "--apply")
	if err == nil || !strings.Contains(err.Error(), `"gpc" is not in dns.providers`) {
		t.Fatalf("got %v", err)
	}
}

func TestWriterRemoveNamesTheTSIGFilesAndNoWriterToAddAsTheNextStep(t *testing.T) {
	p := newRemoveProject(t)
	p.hasWriterAtMain(t)
	out := p.remove(t, "cluster", "dns", "writer", "remove", "ci", "main", "--apply")
	contains(t, out, "a key for main in kubernetes/ci/controllers/adi-bridge-tsig.sops.yaml and kubernetes/ci/configs/adi-bridge-tsig.sops.yaml,")
	if strings.Contains(out, "run `autark8s cluster dns writer add") || strings.Contains(out, "has no writer") {
		t.Errorf("it says to add the writer again, or that there was none:\n%s", out)
	}
}
