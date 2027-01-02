// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"reflect"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/project"
)

const usedDNS = `dns: { infra: { zone: infra.example.com, provider: main, parent: example.com },
providers: { main: { driver: rfc2136, credentials: dns/main.sops.yaml }, other: { driver: rfc2136, credentials: dns/other.sops.yaml }, idle: { driver: rfc2136, credentials: dns/idle.sops.yaml } },
zones: { example.com: { provider: main }, apps.example.com: { provider: main, parent: example.com }, eu.example.org: { provider: other } } }
`

func TestDNSUseIsWhatEachClusterWritesAndWhatHoldsEachZone(t *testing.T) {
	root := withClusters(t, usedDNS, "dns: { app_zones: [eu.example.org, apps.example.com], writers: { other: someone } }\n")
	// ci has only a writer left at a provider it writes nothing at.
	writeFile(t, root, project.DNSWriterPath("ci", "other"), "unread\n")
	writeFile(t, root, project.DNSWriterPath("demo", "main"), "unread\n")

	use, err := Open(root).DNSUse()
	if err != nil {
		t.Fatal(err)
	}
	writer := func(cluster, provider, identity string, has bool, zones ...string) ProviderWriter {
		return ProviderWriter{Provider: provider, StatedWriter: StatedWriter{Identity: identity, File: project.DNSWriterPath(cluster, provider), HasFile: has}, Zones: zones}
	}
	want := []ClusterUse{
		{
			Cluster: "ci",
			Zones:   []WrittenZone{{Name: "ci.infra.example.com", Provider: "main", Infra: true}},
			Writers: []ProviderWriter{writer("ci", "main", "", false, "ci.infra.example.com"), writer("ci", "other", "", true)},
		},
		{
			Cluster:  "demo",
			AppZones: []string{"eu.example.org", "apps.example.com"},
			Zones: []WrittenZone{
				{Name: "demo.infra.example.com", Provider: "main", Infra: true},
				{Name: "eu.example.org", Provider: "other"},
				{Name: "apps.example.com", Provider: "main"},
			},
			Writers: []ProviderWriter{
				writer("demo", "main", "", true, "demo.infra.example.com", "apps.example.com"),
				writer("demo", "other", "someone", false, "eu.example.org"),
			},
		},
	}
	if !reflect.DeepEqual(use.Clusters, want) {
		t.Errorf("clusters:\n%+v\nwant\n%+v", use.Clusters, want)
	}
	zones := []ZoneUse{
		{Name: "infra.example.com", Provider: "main", Parent: "example.com", Domain: true},
		{Name: "apps.example.com", Provider: "main", Parent: "example.com", Clusters: []string{"demo"}},
		{Name: "eu.example.org", Provider: "other", Clusters: []string{"demo"}},
		{Name: "example.com", Provider: "main", DomainParent: true, Children: []string{"apps.example.com"}},
	}
	if !reflect.DeepEqual(use.Zones, zones) {
		t.Errorf("zones:\n%+v\nwant\n%+v", use.Zones, zones)
	}

	manual := `dns: { infra: { zone: infra.example.com },
providers: { main: { driver: rfc2136, credentials: dns/main.sops.yaml } },
zones: { example.com: { provider: main }, infra.example.com: { provider: main, parent: example.com } } }
`
	if use, err = Open(withClusters(t, manual, "")).DNSUse(); err != nil {
		t.Fatal(err)
	}
	domain := ZoneUse{Name: "infra.example.com", Provider: "main", Parent: "example.com", Domain: true}
	if !reflect.DeepEqual(use.Zones[0], domain) {
		t.Errorf("the domain:\n%+v\nwant\n%+v", use.Zones[0], domain)
	}
}

func TestDNSUseHasAWriterLeftAtAProviderThatTheProjectNoLongerStates(t *testing.T) {
	root := withClusters(t, usedDNS, "dns: { writers: { stated: someone } }\n")
	writeFile(t, root, project.DNSWriterPath("demo", "filed"), "unread\n")
	use, err := Open(root).DNSUse("demo")
	if err != nil {
		t.Fatal(err)
	}
	want := []ProviderWriter{
		{Provider: "main", StatedWriter: StatedWriter{File: project.DNSWriterPath("demo", "main")}, Zones: []string{"demo.infra.example.com"}},
		{Provider: "filed", StatedWriter: StatedWriter{File: project.DNSWriterPath("demo", "filed"), HasFile: true}},
		{Provider: "stated", StatedWriter: StatedWriter{Identity: "someone", File: project.DNSWriterPath("demo", "stated")}},
	}
	if got := use.Clusters[0].Writers; !reflect.DeepEqual(got, want) {
		t.Errorf("writers:\n%+v\nwant\n%+v", got, want)
	}
}
