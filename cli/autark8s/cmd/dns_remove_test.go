// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/entail"
)

// synced writes what sync would, so that a command finds nothing of the project's to write.
func (p writerProject) synced(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", p.stubPath)
	defer t.Setenv("PATH", p.realPath)
	if out, err := p.sync(t, noTerminal(), "--files-only"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestRemoveWithoutApplyWritesNothing(t *testing.T) {
	p := newRemoveProject(t)
	p.writesAtOther(t, "apps.example.org")
	before := projectTree(t, p.root)
	for _, c := range []struct {
		args []string
		// ofWriters are the lines on a writer's file, its place in the list and its identity.
		ofWriters []string
	}{
		{[]string{"cluster", "dns", "remove", "ci", "apps.example.org"}, []string{
			"would remove dns.writers.other from " + writerCluster + ": ci writes no other zone at other",
		}},
		{[]string{"cluster", "dns", "writer", "remove", "ci", "other"}, []string{
			"would remove " + otherWriterFile,
			"would remove dns-other.sops.yaml from " + controllersList,
			"would remove dns.writers.other from " + writerCluster,
		}},
		{[]string{"dns", "zone", "remove", "www.example.org"}, nil},
	} {
		out := p.remove(t, c.args...)
		contains(t, out, "would remove")
		var ofWriters []string
		for line := range strings.Lines(out) {
			if strings.HasPrefix(line, "would ") && (strings.Contains(line, ".sops.yaml") || strings.Contains(line, "dns.writers")) {
				ofWriters = append(ofWriters, strings.TrimSuffix(line, "\n"))
			}
		}
		if !slices.Equal(ofWriters, c.ofWriters) {
			t.Errorf("%v shows of writers\n%q\nwant\n%q", c.args, ofWriters, c.ofWriters)
		}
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
		if strings.Contains(out, "would remove") || strings.Contains(out, "stays at") {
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

func TestWriterRemoveNamesNoCertificatesForAClusterWithNoACMEIssuer(t *testing.T) {
	p := newRemoveProject(t)
	p.hasWriterAtMain(t)
	p.write(t, writerCluster, strings.Replace(p.read(t, writerCluster), "issuers: [letsencrypt-dns01]", "issuers: []", 1))
	out := p.remove(t, "cluster", "dns", "writer", "remove", "ci", "main")
	contains(t, out, "warning: external-dns of ci stop")
	if strings.Contains(out, "certificates") {
		t.Errorf("it names certificates:\n%s", out)
	}
}

func TestWriterRemoveNamesOnlyTheZonesThatStop(t *testing.T) {
	p := newRemoveProject(t)
	p.hasWriterAtMain(t)
	p.writesAtOther(t, "apps.example.org")
	for provider, stop := range map[string]string{"main": "stop for dev.example.com, ci.infra.example.com at main: ", "other": "stop for apps.example.org at other: "} {
		contains(t, p.remove(t, "cluster", "dns", "writer", "remove", "ci", provider), stop)
	}
}
