// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"maps"
	"strings"
	"testing"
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
	for _, args := range [][]string{
		{"cluster", "dns", "remove", "ci", "apps.example.org"},
		{"cluster", "dns", "writer", "remove", "ci", "other"},
		{"dns", "zone", "remove", "www.example.org"},
	} {
		contains(t, p.remove(t, args...), "would remove")
		if !maps.Equal(before, projectTree(t, p.root)) {
			t.Errorf("%v changed the project", args)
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
		contains(t, p.remove(t, args...), said, "nothing changed")
		if !maps.Equal(before, projectTree(t, p.root)) {
			t.Errorf("%v changed the project", args)
		}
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
	if strings.Contains(out, "run `autark8s cluster dns writer add") {
		t.Errorf("it says to add the writer again:\n%s", out)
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
