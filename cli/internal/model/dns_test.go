// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology/topologytest"
)

const twoProviders = `dns: { infra: { zone: infra.example.com, provider: main },
providers: { main: { driver: rfc2136, credentials: dns/main.sops.yaml }, other: { driver: rfc2136, credentials: dns/other.sops.yaml } },
zones: { apps.example.com: { provider: main } } }
`

// withParent is twoProviders with a parent for the domain.
var withParent = strings.NewReplacer("provider: main },\nproviders", "provider: main, parent: example.com },\nproviders", "zones: {", "zones: { example.com: { provider: main },").Replace(twoProviders)

// withClusters is a project with these settings and the clusters demo and ci, demo with the lines of its topology file.
func withClusters(t *testing.T, settings, demo string) string {
	t.Helper()
	root := settingsProject(t, settings)
	writeFile(t, root, filepath.Join("topology", "clusters", "demo.yaml"), topologytest.Cluster(t, "name: demo\n"+demo))
	writeFile(t, root, filepath.Join("topology", "clusters", "ci.yaml"), topologytest.Cluster(t, "name: ci\n"))
	return root
}

func TestSettingTheProviderKeepsAWriterThatAnAppZoneStillWrites(t *testing.T) {
	root := withClusters(t, twoProviders, "dns: { app_zones: [apps.example.com], writers: { main: w } }\n")
	_, s := openSettings(t, root)
	change, err := s.SetInfra("", "other", "")
	if err != nil {
		t.Fatal(err)
	}
	want := InfraChange{WasZone: "infra.example.com", Zone: "infra.example.com", WasProvider: "main", Provider: "other", Clusters: []string{"ci", "demo"}}
	if change.WasZone != want.WasZone || change.Zone != want.Zone || change.WasProvider != want.WasProvider || change.Provider != want.Provider || !slices.Equal(change.Clusters, want.Clusters) {
		t.Errorf("%+v, want %+v", change, want)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	holds(t, root, strings.Replace(twoProviders, "provider: main }", "provider: other }", 1))
}

func TestSettingTheProviderKeepsTheParent(t *testing.T) {
	root := withClusters(t, withParent, "")
	_, s := openSettings(t, root)
	if _, err := s.SetInfra("", "other", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	holds(t, root, strings.Replace(withParent, "provider: main, parent", "provider: other, parent", 1))
}

func TestSettingTheZoneRefusesEveryClusterItWouldStop(t *testing.T) {
	root := withClusters(t, twoProviders, "")
	_, s := openSettings(t, root)
	_, err := s.SetInfra("example.org", "", "")
	refused(t, err, "topology/clusters/ci.yaml: api_hostname k8s.ci.infra.example.com")
	refused(t, err, "topology/clusters/demo.yaml: api_hostname k8s.demo.infra.example.com")
}

func TestSettingInfraRefusesAProjectItCanNotState(t *testing.T) {
	for _, c := range []struct{ settings, zone, provider, says string }{
		{"dns: {}\n", "", "main", "the project has no provider"},
		{"dns: { providers: { main: { driver: rfc2136, credentials: dns/main.sops.yaml } } }\n", "", "main", "dns.infra.provider needs dns.infra.zone"},
		{twoProviders, "Example.com.", "", "is not a zone's name"},
		{withParent, "example.org", "", "dns.infra.parent: example.org is not below example.com"},
		{twoProviders + "observabilty: {}\n", "infra.example.com", "other", "observabilty"},
	} {
		root := settingsProject(t, c.settings)
		_, s := openSettings(t, root)
		_, err := s.SetInfra(c.zone, c.provider, "")
		refused(t, err, c.says)
		if got := textOf(t, root, project.File); got != c.settings {
			t.Errorf("%s: the file changed:\n%s", c.says, got)
		}
	}
}

func TestSettingInfraToWhatItIsChangesNothing(t *testing.T) {
	root := withClusters(t, twoProviders, "")
	_, s := openSettings(t, root)
	change, err := s.SetInfra("infra.example.com", "main", "")
	if err != nil || change.Changes() {
		t.Fatalf("%+v, %v", change, err)
	}
}

func TestTheProvidersAreNamedInOrder(t *testing.T) {
	for settings, want := range map[string][]string{twoProviders: {"main", "other"}, "dns: {}\n": nil} {
		_, s := openSettings(t, settingsProject(t, settings))
		if got := s.DNSProviders(); !slices.Equal(got, want) {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

func TestSettingInfraRefusesTheClustersOwnZoneNameAtTwoProviders(t *testing.T) {
	settings := strings.Replace(twoProviders, "apps.example.com:", "demo.infra.example.com:", 1)
	root := withClusters(t, settings, "dns: { app_zones: [demo.infra.example.com] }\n")
	_, s := openSettings(t, root)
	_, err := s.SetInfra("", "other", "")
	refused(t, err, "topology/clusters/demo.yaml: dns.zones: demo.infra.example.com at other and demo.infra.example.com at main hold the same name")
	if got := textOf(t, root, project.File); got != settings {
		t.Errorf("the file changed:\n%s", got)
	}
}

// Whether the infra zone's own name is held depends on what the driver can do, which sync asks.
func TestSettingTheProviderMovesTheAppZoneThatIsTheInfraZone(t *testing.T) {
	settings := strings.Replace(twoProviders, "apps.example.com:", "infra.example.com:", 1)
	root := withClusters(t, settings, "dns: { app_zones: [infra.example.com] }\n")
	_, s := openSettings(t, root)
	change, err := s.SetInfra("", "other", "")
	if err != nil {
		t.Fatal(err)
	}
	if change.ZoneWasProvider != "main" {
		t.Errorf("the zone's entry was at %q, want main", change.ZoneWasProvider)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	holds(t, root, strings.NewReplacer("provider: main },\nproviders", "provider: other },\nproviders", "infra.example.com: { provider: main }", "infra.example.com: { provider: other }").Replace(settings))
}

func TestAddingAZoneRefusesWithoutOneProviderToServeIt(t *testing.T) {
	for _, c := range []struct{ settings, says string }{
		{"dns: {}\n", "autark8s dns provider add <name> --driver <driver>"},
		{twoProviders, "several DNS providers, main, other"},
	} {
		_, s := openSettings(t, settingsProject(t, c.settings))
		_, err := s.AddZone("example.com", project.DNSZone{})
		refused(t, err, c.says)
	}
}

func TestAddingAZoneThatIsStatedChangesNothing(t *testing.T) {
	_, s := openSettings(t, settingsProject(t, withParent))
	for _, zone := range []project.DNSZone{{Provider: "main"}, {}} {
		if zone.Provider == "" {
			// A project with one provider needs none given.
			_, s = openSettings(t, settingsProject(t, strings.Replace(withParent, ", other: { driver: rfc2136, credentials: dns/other.sops.yaml }", "", 1)))
		}
		change, err := s.AddZone("apps.example.com", zone)
		if err != nil || change.Added {
			t.Errorf("%+v, %v", change, err)
		}
	}
}

func TestAddingAZoneRefusesAnotherParentThanItHas(t *testing.T) {
	below := strings.Replace(withParent, "apps.example.com: { provider: main }", "apps.example.com: { provider: main, parent: example.com }", 1)
	for _, c := range []struct{ settings, parent, says string }{
		{withParent, "example.com", "dns.zones.apps.example.com is stated already (provider: main): to move it, edit that entry"},
		{below, "com.example", "dns.zones.apps.example.com is stated already (provider: main, parent: example.com): to move it, edit that entry"},
	} {
		_, s := openSettings(t, settingsProject(t, c.settings))
		_, err := s.AddZone("apps.example.com", project.DNSZone{Provider: "main", Parent: c.parent})
		refused(t, err, c.says)
	}
}

func TestAProvidersUsersAreTheClustersThatWriteZonesAtIt(t *testing.T) {
	root := withClusters(t, strings.Replace(twoProviders, "apps.example.com: { provider: main }", "apps.example.com: { provider: other }", 1), "dns: { app_zones: [apps.example.com], writers: { other: w } }\n")
	for name, want := range map[string][]string{"main": {"ci", "demo"}, "other": {"demo"}, "new": nil} {
		_, s := openSettings(t, root)
		change, err := s.SetProvider(name, project.DNSProvider{Driver: "rfc2136", Credentials: project.DNSCredentialsPath(name)})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var users []string
		for _, u := range change.Users {
			users = append(users, u.Cluster)
		}
		if !slices.Equal(users, want) {
			t.Errorf("%s is used by %v, want %v", name, users, want)
		}
	}
}

func TestAddingAZoneUsesAParentThatIsStatedAtItsOwnProvider(t *testing.T) {
	root := settingsProject(t, withParent)
	_, s := openSettings(t, root)
	change, err := s.AddZone("new.example.com", project.DNSZone{Provider: "other", Parent: "example.com"})
	if err != nil || change.ParentAdded {
		t.Fatalf("%+v, %v", change, err)
	}
	dns, err := s.DNS()
	if err != nil || dns.Zones["example.com"].Provider != "main" {
		t.Errorf("%+v, %v", dns.Zones, err)
	}
}
