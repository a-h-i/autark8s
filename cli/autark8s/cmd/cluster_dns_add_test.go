// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
)

// refusedZone runs cluster dns add, and checks that it is refused before it asks anything, with the project as it was.
func (p writerProject) refusedZone(t *testing.T, args []string, named ...string) {
	t.Helper()
	before := projectTree(t, p.root)
	out, err := p.zoneAdd(t, typed("y", "", "y"), args...)
	if err == nil {
		t.Fatalf("accepted:\n%s", out)
	}
	contains(t, err.Error(), named...)
	asksNothing(t, out)
	if strings.Contains(out, "add it?") || strings.Contains(out, "parent zone") {
		t.Errorf("it asked:\n%s", out)
	}
	if !maps.Equal(before, projectTree(t, p.root)) {
		t.Error("a refused run changed the project")
	}
}

func TestClusterDNSAddRefusesBeforeItAsks(t *testing.T) {
	p := newWriterProject(t)
	p.refusedZone(t, []string{"ci", "Apps.Example.Org"}, "Apps.Example.Org")
	p.refusedZone(t, []string{"ci", "apps.example.org", "--provider", ""}, "--provider is empty")
	dnstest.Capabilities(t, "fake", "")
	p.refusedZone(t, []string{"ci", "apps.example.org", "--parent", "example.org"}, "can't make zones", "omit --parent")
	p.refusedZone(t, []string{"ci", "apps.example.org", "--writer", writerIdentity}, "can't grant", "leave --writer out")
}

func TestClusterDNSAddWithSeveralProviders(t *testing.T) {
	p := newWriterProject(t)
	p.write(t, "autark8s.yaml", strings.Replace(p.read(t, "autark8s.yaml"), "providers: {", "providers: { other: { driver: fake, credentials: dns/other.sops.yaml, image: registry.example.com/adi-driver-fake },", 1))
	before := projectTree(t, p.root)
	out, err := p.zoneAdd(t, noTerminal(), "ci", "apps.example.org")
	if err == nil {
		t.Fatalf("accepted:\n%s", out)
	}
	contains(t, err.Error(), "missing --provider: the project has main, other")
	// A zone that the project states needs no --provider.
	out = p.mustZoneAdd(t, noTerminal(), "ci", "example.com", "--credentials", p.credentialsFile(t))
	contains(t, out, "dns.app_zones in topology/clusters/ci.yaml: example.com added")
	if !maps.Equal(before, projectTree(t, p.root)) {
		t.Error("a dry run changed the project")
	}
}

func TestClusterDNSAddAsksOnlyWhatTheZoneNeeds(t *testing.T) {
	t.Run("a zone the project states", func(t *testing.T) {
		p := newWriterProject(t)
		p.hasWriterByHand(t)
		p.statesIdentity(t)
		p.atTerminal(t, []string{"y"}, []string{"example.com is in autark8s.yaml already", "dns.writers.main is " + writerIdentity + ": the sync grants it example.com"}, "ci", "example.com")
	})
	t.Run("a new zone whose provider's driver can't make zones", func(t *testing.T) {
		p := newWriterProject(t)
		p.write(t, "autark8s.yaml", strings.ReplaceAll(p.read(t, "autark8s.yaml"), ", parent: example.com", ""))
		dnstest.Capabilities(t, "fake", "")
		p.hasWriterByHand(t)
		p.atTerminal(t, []string{"y", "y"}, []string{"dns.zones.apps.example.org: provider main\n", "make sure apps.example.org exists at main"}, "ci", "apps.example.org")
	})
}

// credentialsFile is a file of the adopter's own, outside the project.
func (p writerProject) credentialsFile(t *testing.T) string {
	t.Helper()
	file := t.TempDir() + "/writer.yaml"
	writeFile(t, file, "key_id: "+secondID+"\ntoken: "+secondToken+"\n")
	return file
}

func TestClusterDNSAddWithAWriterThatIsThere(t *testing.T) {
	p := newWriterProject(t)
	p.hasWriterByHand(t)
	p.statesIdentity(t)
	p.synced(t)
	before := projectTree(t, p.root)
	out := p.mustZoneAdd(t, noTerminal(), "ci", "dev.example.com", "--apply")
	contains(t, out, "nothing changed")
	if !maps.Equal(before, projectTree(t, p.root)) {
		t.Error("a zone the cluster has changed the project")
	}
	file := p.credentialsFile(t)
	out = p.mustZoneAdd(t, noTerminal(), "ci", "dev.example.com", "--credentials", file, "--apply")
	contains(t, out, writerFile+": new credentials in place of those there", "delete "+file, "next: commit and push, and Flux gives ci the new credentials")
	p.holds(t, map[string]string{"key_id": secondID, "token": secondToken})
}

func TestClusterDNSAddWithApplyAsksNoParent(t *testing.T) {
	p := newWriterProject(t)
	p.hasWriterByHand(t)
	out := p.mustZoneAdd(t, typed(), "ci", "apps.example.org", "--apply")
	contains(t, out, "dns.zones.apps.example.org: provider main\n")
	if strings.Contains(out, "parent zone") {
		t.Errorf("it asked for a parent:\n%s", out)
	}
}

func TestClusterDNSAddDeclined(t *testing.T) {
	p := newWriterProject(t)
	before := projectTree(t, p.root)
	out := p.mustZoneAdd(t, typed("n"), "ci", "apps.example.org")
	contains(t, out, "nothing changed")
	if !maps.Equal(before, projectTree(t, p.root)) {
		t.Error("a declined run changed the project")
	}
}

func TestClusterDNSAddGivesAClusterWithoutDNSItsFirstZone(t *testing.T) {
	p := newWriterProject(t)
	p.write(t, writerCluster, strings.Replace(p.read(t, writerCluster), "dns: { app_zones: [dev.example.com] }\n", "", 1))
	p.hasWriterByHand(t)
	p.mustZoneAdd(t, noTerminal(), "ci", "dev.example.com", "--apply")
	if appZones, _ := p.clusterDNS(t, "ci"); !slices.Equal(appZones, []string{"dev.example.com"}) {
		t.Errorf("the app zones are %v", appZones)
	}
}

func TestClusterDNSAddThatFailsAfterTheProjectFileIsFinishedByRunningItAgain(t *testing.T) {
	p := newWriterProject(t)
	p.hasWriterByHand(t)
	topology := filepath.Join(p.root, "topology", "clusters")
	if err := os.Chmod(topology, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(topology, 0o700) })
	args := []string{"ci", "apps.example.org", "--apply"}
	out, err := p.zoneAdd(t, noTerminal(), args...)
	if err == nil {
		t.Skip("the folder takes a write as this user")
	}
	contains(t, out, "changed autark8s.yaml", "run this command again to finish")
	if strings.Contains(out, "next: ") {
		t.Errorf("it goes on as if the zone was added:\n%s", out)
	}
	if err := os.Chmod(topology, 0o700); err != nil {
		t.Fatal(err)
	}
	before := projectTree(t, p.root)
	contains(t, p.mustZoneAdd(t, noTerminal(), args...), "apps.example.org is in autark8s.yaml already")
	p.changedSince(t, before, writerCluster)
}
