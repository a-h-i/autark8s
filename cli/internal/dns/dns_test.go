// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func TestMain(m *testing.M) {
	dnstest.Serve()
	os.Exit(m.Run())
}

// world is a project with the providers main (driver fake) and aws (driver other), and the cluster ci with one control
// plane on h1 and one on h2.
type world struct {
	fake    dnstest.Fake
	dns     project.DNS
	cluster topology.Cluster
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{fake: dnstest.Install(t, "fake", "other")}
	w.dns.Infra.Zone, w.dns.Infra.Provider = "infra.example.com", "main"
	w.dns.Providers = map[string]project.DNSProvider{
		"main": {Driver: "fake", Credentials: "dns/main.sops.yaml"},
		"aws":  {Driver: "other", Credentials: "dns/aws.sops.yaml"},
	}
	w.dns.Zones = map[string]project.DNSZone{
		"example.com":      {Provider: "main"},
		"dev.example.com":  {Provider: "main", Parent: "example.com"},
		"wiki.example.org": {Provider: "aws"},
	}
	w.cluster = topology.Cluster{Name: "ci", APIHostname: "k8s.ci.infra.example.com", Nodes: []topology.Node{
		{Name: "cp-1", Host: "h1", ControlPlane: true}, {Name: "cp-2", Host: "h2", ControlPlane: true}, {Name: "w", Host: "h3"},
	}}
	w.fake.AddZone(t, "infra.example.com")
	w.fake.AddZone(t, "example.com")
	w.fake.AddZone(t, "wiki.example.org")
	return w
}

var addresses = map[string]string{"h1": "203.0.113.1", "h2": "203.0.113.2", "h3": "203.0.113.3"}

func address(host string) (string, error) { return addresses[host], nil }

// sync runs what cluster sync does for DNS: the dry run, and with apply the changes. It returns what both printed.
func (w *world) sync(t *testing.T, apply bool) (string, error) {
	t.Helper()
	ctx := context.Background()
	env, err := tool.For(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	drivers, err := dns.OpenAll(ctx, env, w.dns, w.cluster)
	if err != nil {
		return "", err
	}
	for _, d := range drivers {
		d.Login(map[string]string{"token": dnstest.Credential})
	}
	wanted, err := dns.Want(w.dns, w.cluster, address, func(p, c string) bool { return drivers[p].Has(c) })
	if err != nil {
		return "", err
	}
	plan, err := dns.NewPlan(ctx, wanted, drivers)
	if err != nil {
		return "", err
	}
	var out bytes.Buffer
	plan.Print(&out)
	wantEachPrintedChange(t, plan, out.String())
	if plan.Empty() {
		fmt.Fprintln(&out, "(the plan is empty)")
	}
	if apply {
		err = plan.Apply(ctx, &out)
	}
	return out.String(), err
}

func (w *world) mustSync(t *testing.T, apply bool) string {
	t.Helper()
	out, err := w.sync(t, apply)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return out
}

func wantLines(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func wantIn(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(out, s) {
			t.Errorf("no %q in:\n%s", s, out)
		}
	}
}

func TestSyncMakesTheInfraZoneItsRecordsAndItsDelegationThenChangesNothing(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	out := w.mustSync(t, false)
	wantIn(t, out,
		"dns: would make the zone ci.infra.example.com at main",
		"dns: would write k8s.ci.infra.example.com A 203.0.113.1, 203.0.113.2 in ci.infra.example.com",
		"dns: would delegate ci.infra.example.com from infra.example.com at main, to the name servers it is made with")
	if w.fake.Sets(t, "ci.infra.example.com") != nil {
		t.Fatal("the dry run changed the zone")
	}

	w.mustSync(t, true)
	wantLines(t, w.fake.Sets(t, "ci.infra.example.com"),
		"_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"_autark8s-zone.ci.infra.example.com TXT heritage=autark8s",
		"k8s.ci.infra.example.com A 203.0.113.1,203.0.113.2")
	wantLines(t, w.fake.Sets(t, "infra.example.com"),
		"_autark8s-ns-ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"ci.infra.example.com NS ns1.fake.test,ns2.fake.test")

	var order []string
	for _, l := range w.fake.Read(t).Log {
		if op, _, _ := strings.Cut(l, " argv="); strings.HasPrefix(op, "zone-ensure") || strings.HasPrefix(op, "records-apply") {
			order = append(order, op)
		}
	}
	// The zone, its marker, the records' markers, the records, then the delegation's marker and the delegation.
	wantLines(t, order, "zone-ensure ci.infra.example.com", "records-apply ci.infra.example.com", "records-apply ci.infra.example.com",
		"records-apply ci.infra.example.com", "records-apply infra.example.com", "records-apply infra.example.com")

	wantIn(t, w.mustSync(t, true), "(the plan is empty)")
}

func TestSyncPassesTheCredentialsOnStdinOnly(t *testing.T) {
	w := newWorld(t)
	w.mustSync(t, true)
	for _, l := range w.fake.Read(t).Log {
		if strings.Contains(l, dnstest.Credential) {
			t.Errorf("a driver's arguments hold the credential: %s", l)
		}
	}
}

func TestSyncWithoutZonesWritesTheClustersRecordsIntoTheInfraZone(t *testing.T) {
	w := newWorld(t)
	out := w.mustSync(t, true)
	wantIn(t, out, "the cluster's records go into infra.example.com, under ci.infra.example.com, and its writer can write all of infra.example.com")
	wantLines(t, w.fake.Sets(t, "infra.example.com"),
		"_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"k8s.ci.infra.example.com A 203.0.113.1,203.0.113.2")
	if w.fake.Read(t).Zones["ci.infra.example.com"] != nil {
		t.Error("a zone of the cluster's own was made")
	}
	wantIn(t, w.mustSync(t, true), "(the plan is empty)")
}

func TestSyncWithoutZonesNotesAServerThatWontSayWhetherItHoldsTheClustersZone(t *testing.T) {
	w := newWorld(t)
	s := w.fake.Read(t)
	s.Refuse = append(s.Refuse, "records-list ci.infra.example.com")
	w.fake.Write(t, s)
	wantIn(t, w.mustSync(t, true), "main wouldn't say whether it holds a zone ci.infra.example.com, which would hide the cluster's records: make sure it doesn't")
}

func TestSyncWithoutZonesRefusesAZoneOfTheClustersNameThatWouldHideTheRecords(t *testing.T) {
	w := newWorld(t)
	w.mustSync(t, true)
	w.fake.AddZone(t, "ci.infra.example.com")
	_, err := w.sync(t, false)
	if err == nil || !strings.Contains(err.Error(), "the zone ci.infra.example.com exists at main and hides the cluster's records") {
		t.Fatalf("got %v", err)
	}
	wantLines(t, w.fake.Sets(t, "ci.infra.example.com"))
}

func TestSyncWithoutZonesGrantsTheWriterTheWholeInfraZone(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "writer-grants")
	w.cluster.DNS.Writers = map[string]string{"main": "writer-ci"}
	wantIn(t, w.mustSync(t, false),
		"its writer can write all of infra.example.com",
		"dns: would grant writer-ci the right to write infra.example.com")
	w.mustSync(t, true)
	if g := w.fake.Read(t).Zones["infra.example.com"].Grants; !slices.Equal(g, []string{"writer-ci"}) {
		t.Errorf("infra.example.com grants %v", g)
	}
	wantIn(t, w.mustSync(t, true), "(the plan is empty)")
}

func TestSyncWithoutZonesRefusesADelegationThatWouldHideTheRecords(t *testing.T) {
	w := newWorld(t)
	w.fake.Put(t, "infra.example.com", &adiv1.RecordSet{Name: "ci.infra.example.com", Type: "NS", Ttl: 60, Values: []string{"ns1.fake.test"}})
	_, err := w.sync(t, false)
	if err == nil || !strings.Contains(err.Error(), "infra.example.com delegates ci.infra.example.com, which would hide the cluster's records") {
		t.Fatalf("got %v", err)
	}
}

func TestSyncChangesTheAPIRecordWhenAControlPlaneHostGoes(t *testing.T) {
	w := newWorld(t)
	w.mustSync(t, true)
	w.cluster.Nodes = w.cluster.Nodes[1:]
	wantIn(t, w.mustSync(t, true), "dns: done: change k8s.ci.infra.example.com A 203.0.113.2 in infra.example.com, from 203.0.113.1, 203.0.113.2")
	wantLines(t, w.fake.Sets(t, "infra.example.com"),
		"_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"k8s.ci.infra.example.com A 203.0.113.2")
}

func TestSyncRefusesTheDelegationItWroteWhenTheDriverStopsMakingZones(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	w.mustSync(t, true)
	dnstest.Capabilities(t, "fake")
	if _, err := w.sync(t, false); err == nil || !strings.Contains(err.Error(), "remove the delegation") {
		t.Fatalf("got %v", err)
	}
	wantLines(t, w.fake.Sets(t, "infra.example.com"),
		"_autark8s-ns-ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"ci.infra.example.com NS ns1.fake.test,ns2.fake.test")
}

func TestSyncRefusesARecordItHasNotMarked(t *testing.T) {
	w := newWorld(t)
	w.fake.Put(t, "infra.example.com", &adiv1.RecordSet{Name: "k8s.ci.infra.example.com", Type: "A", Ttl: 60, Values: []string{"198.51.100.7"}})
	_, err := w.sync(t, true)
	if err == nil || !strings.Contains(err.Error(), "k8s.ci.infra.example.com A in infra.example.com exists and has no autark8s marker") {
		t.Fatalf("got %v", err)
	}
	wantLines(t, w.fake.Sets(t, "infra.example.com"), "k8s.ci.infra.example.com A 198.51.100.7")
}

func TestSyncRefusesADelegationItHasNotMarkedBeforeMakingTheZone(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	w.fake.Put(t, "infra.example.com", &adiv1.RecordSet{Name: "ci.infra.example.com", Type: "NS", Ttl: 60, Values: []string{"ns.elsewhere.test"}})
	_, err := w.sync(t, false)
	if err == nil || !strings.Contains(err.Error(), "ci.infra.example.com NS in infra.example.com exists and has no autark8s marker") {
		t.Fatalf("the dry run gave %v", err)
	}
	if _, err := w.sync(t, true); err == nil {
		t.Fatal("applied")
	}
	if w.fake.Read(t).Zones["ci.infra.example.com"] != nil {
		t.Error("the zone was made")
	}
}

func TestSyncLowerCasesTheAPIName(t *testing.T) {
	w := newWorld(t)
	w.cluster.APIHostname = "K8s.CI.infra.example.com"
	w.mustSync(t, true)
	wantLines(t, w.fake.Sets(t, "infra.example.com"),
		"_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"k8s.ci.infra.example.com A 203.0.113.1,203.0.113.2")
	wantIn(t, w.mustSync(t, true), "(the plan is empty)")
}

func TestSyncRefusesARecordAnotherClusterMarked(t *testing.T) {
	w := newWorld(t)
	w.fake.Put(t, "infra.example.com", &adiv1.RecordSet{Name: "k8s.ci.infra.example.com", Type: "A", Ttl: 60, Values: []string{"198.51.100.7"}})
	w.fake.Put(t, "infra.example.com", &adiv1.RecordSet{Name: "_autark8s-a-k8s.ci.infra.example.com", Type: "TXT", Ttl: 60, Values: []string{"heritage=autark8s,cluster=old"}})
	_, err := w.sync(t, true)
	if err == nil || !strings.Contains(err.Error(), "is marked as the cluster old's, not the cluster ci's") {
		t.Fatalf("got %v", err)
	}
}

func TestSyncMakesAnAppZoneDelegatedForTheProjectAndKeepsItWhenTheClusterDropsIt(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	w.cluster.DNS.AppZones = []string{"dev.example.com", "wiki.example.org"}
	w.mustSync(t, true)
	wantLines(t, w.fake.Sets(t, "example.com"),
		"_autark8s-ns-dev.example.com TXT heritage=autark8s,project",
		"dev.example.com NS ns1.fake.test,ns2.fake.test")
	wantLines(t, w.fake.Sets(t, "dev.example.com"), "_autark8s-zone.dev.example.com TXT heritage=autark8s")
	wantLines(t, w.fake.Sets(t, "wiki.example.org"))

	w.cluster.DNS.AppZones = nil
	wantIn(t, w.mustSync(t, true), "(the plan is empty)")
	if w.fake.Read(t).Zones["dev.example.com"] == nil || len(w.fake.Sets(t, "example.com")) != 2 {
		t.Fatal("the app zone or its delegation went with the cluster")
	}
}

func TestSyncRefusesAMissingZoneWithTheWayOnThatWorks(t *testing.T) {
	const makeIt = ": make it there and delegate it from its parent, then run sync again"
	for _, tc := range []struct {
		name, capabilities, missing string
		appZones                    []string
		want                        string
	}{
		{"the domain's, on a driver that can make zones", "zones", "infra.example.com", nil,
			"there is no zone infra.example.com at main: make it there and delegate it from its parent, or set dns.infra.parent to a zone of dns.zones above it for sync to make it, then run sync again"},
		{"the domain's, on a driver that can't", "", "infra.example.com", nil,
			"there is no zone infra.example.com at main" + makeIt},
		{"an app zone's parent", "zones", "example.com", []string{"dev.example.com"},
			"there is no zone example.com at main" + makeIt},
		{"an app zone right below a top-level domain, on a driver that can make zones", "zones", "example.com", []string{"example.com"},
			"there is no zone example.com at main" + makeIt},
		{"an app zone with no parent, on a driver that can make zones", "zones", "app.example.com", []string{"app.example.com"},
			"there is no zone app.example.com at main: make it, or give it a parent in dns.zones for autark8s to make it"},
		{"an app zone right below a top-level domain, on a driver that can't", "", "example.com", []string{"example.com"},
			"there is no zone example.com at main" + makeIt},
		{"an app zone with no parent, on a driver that can't", "", "app.example.com", []string{"app.example.com"},
			"there is no zone app.example.com at main" + makeIt},
		{"an app zone's parent that could have one itself", "zones", "apps.example.com", []string{"new.apps.example.com"},
			"there is no zone apps.example.com at main" + makeIt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			w.dns.Zones["app.example.com"] = project.DNSZone{Provider: "main"}
			w.dns.Zones["apps.example.com"] = project.DNSZone{Provider: "main"}
			w.dns.Zones["new.apps.example.com"] = project.DNSZone{Provider: "main", Parent: "apps.example.com"}
			dnstest.Capabilities(t, "fake", tc.capabilities)
			w.fake.RemoveZone(t, tc.missing)
			w.cluster.DNS.AppZones = tc.appZones
			if _, err := w.sync(t, true); err == nil || err.Error() != tc.want {
				t.Errorf("got  %v\nwant %s", err, tc.want)
			}
		})
	}
}

func TestSyncReadsAZoneOfOneNameAtEachProviderByItself(t *testing.T) {
	const infra, sub = "infra.example.com", "sub.infra.example.com"
	for _, tc := range []struct {
		name, at string // at is the one provider that holds infra.example.com
		zones    map[string]project.DNSZone
		appZone  string
		want     string
	}{
		{"an app zone missing where the domain's exists", "main", map[string]project.DNSZone{infra: {Provider: "aws"}}, infra,
			"there is no zone infra.example.com at aws"},
		{"an app zone's parent missing where the domain's exists", "main", map[string]project.DNSZone{infra: {Provider: "aws"}, sub: {Provider: "main", Parent: infra}}, sub,
			"there is no zone infra.example.com at aws"},
		{"the domain's zone missing where an app zone exists", "aws", map[string]project.DNSZone{infra: {Provider: "aws"}}, infra,
			"there is no zone infra.example.com at main"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			dnstest.Capabilities(t, "fake", "zones")
			aws := w.fake.Separate(t, "other")
			if tc.at == "aws" {
				w.fake.RemoveZone(t, infra)
				aws.AddZone(t, infra)
			}
			w.dns.Zones, w.cluster.DNS.AppZones = tc.zones, []string{tc.appZone}
			for _, apply := range []bool{false, true} {
				if _, err := w.sync(t, apply); err == nil || !strings.HasPrefix(err.Error(), tc.want+": ") {
					t.Errorf("apply %v: got %v, want %s", apply, err, tc.want)
				}
			}
			for _, l := range append(w.fake.Read(t).Log, aws.Read(t).Log...) {
				if strings.HasPrefix(l, "zone-ensure") || strings.HasPrefix(l, "records-apply") {
					t.Errorf("the refused sync changed DNS: %s", l)
				}
			}
		})
	}
}

func TestSyncCleansUpAZoneOfOneNameAtEachProviderByItself(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	aws := w.fake.Separate(t, "other")
	aws.AddZone(t, "infra.example.com")
	stale := []*adiv1.RecordSet{
		{Name: "ci.infra.example.com", Type: "NS", Ttl: 300, Values: []string{"old.test"}},
		{Name: "_autark8s-ns-ci.infra.example.com", Type: "TXT", Ttl: 300, Values: []string{"heritage=autark8s,cluster=ci"}},
	}
	for _, set := range stale {
		aws.Put(t, "infra.example.com", set)
	}
	w.dns.Zones["infra.example.com"] = project.DNSZone{Provider: "aws"}
	w.cluster.DNS.AppZones = []string{"infra.example.com"}
	const line = "delete ci.infra.example.com NS old.test from infra.example.com at aws\n"
	wantIn(t, w.mustSync(t, false), "dns: would "+line)
	wantIn(t, w.mustSync(t, true), "dns: done: "+line)
	wantLines(t, aws.Sets(t, "infra.example.com"))
	wantLines(t, w.fake.Sets(t, "infra.example.com"),
		"_autark8s-ns-ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"ci.infra.example.com NS ns1.fake.test,ns2.fake.test")
	wantIn(t, w.mustSync(t, true), "(the plan is empty)")
}

// withoutTheDomainsZone is the world without the zone of its domain, whose dns.infra.parent is example.com at
// parentProvider.
func withoutTheDomainsZone(t *testing.T, parentProvider string) *world {
	t.Helper()
	w := newWorld(t)
	w.fake.RemoveZone(t, "infra.example.com")
	w.dns.Infra.Parent = "example.com"
	w.dns.Zones["infra.example.com"] = project.DNSZone{Provider: "main"}
	w.dns.Zones["example.com"] = project.DNSZone{Provider: parentProvider}
	return w
}

func TestSyncDelegatesTheDomainsZoneFromAParentAtAnotherProvider(t *testing.T) {
	w := withoutTheDomainsZone(t, "aws")
	dnstest.Capabilities(t, "fake", "zones")
	w.mustSync(t, true)
	wantLines(t, w.fake.Sets(t, "example.com"),
		"_autark8s-ns-infra.example.com TXT heritage=autark8s,project",
		"infra.example.com NS ns1.fake.test,ns2.fake.test")
	for _, l := range w.fake.Read(t).Log {
		if strings.HasPrefix(l, "records-") && strings.Contains(l, " example.com argv=") && !strings.Contains(l, "/autark8s-dns-other ") {
			t.Errorf("the parent is not reached with its own provider's driver: %s", l)
		}
	}
}

func TestSyncOffersNoParentForADomainThatCanHaveNone(t *testing.T) {
	for name, domain := range map[string]string{
		"right below a top-level domain":         "example.net",
		"with a first label too long to mark it": strings.Repeat("a", 49) + ".example.com",
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			dnstest.Capabilities(t, "fake", "zones")
			w.dns.Infra.Zone, w.cluster.APIHostname = domain, "k8s.ci."+domain
			want := "there is no zone " + domain + " at main: make it there and delegate it from its parent, then run sync again"
			if _, err := w.sync(t, true); err == nil || err.Error() != want {
				t.Errorf("got  %v\nwant %s", err, want)
			}
		})
	}
}

func TestSyncGrantsTheWriterTheDomainsZoneOnlyWhenItIsAnAppZone(t *testing.T) {
	const writer = "ci-writer"
	for name, tc := range map[string]struct{ appZones, want []string }{
		"no app zone": {nil, nil},
		"an app zone": {[]string{"infra.example.com"}, []string{writer}},
	} {
		t.Run(name, func(t *testing.T) {
			w := withoutTheDomainsZone(t, "main")
			dnstest.Capabilities(t, "fake", "zones", "writer-grants")
			w.cluster.DNS.AppZones = tc.appZones
			w.cluster.DNS.Writers = map[string]string{"main": writer}
			w.mustSync(t, true)
			held := w.fake.Read(t).Zones
			wantLines(t, held["infra.example.com"].Grants, tc.want...)
			wantLines(t, held["ci.infra.example.com"].Grants, writer)
		})
	}
}

func TestSyncMakesAnAppZoneBeforeTheDomainsZoneBelowIt(t *testing.T) {
	w := withoutTheDomainsZone(t, "main")
	dnstest.Capabilities(t, "fake", "zones")
	w.dns.Infra.Zone, w.cluster.APIHostname = "infra.dev.example.com", "k8s.ci.infra.dev.example.com"
	w.dns.Infra.Parent = "dev.example.com"
	w.cluster.DNS.AppZones = []string{"dev.example.com"}
	w.mustSync(t, true)
	var made []string
	for _, l := range w.fake.Read(t).Log {
		if zone, ok := strings.CutPrefix(l, "zone-ensure "); ok {
			made = append(made, strings.Fields(zone)[0])
		}
	}
	wantLines(t, made, "dev.example.com", "infra.dev.example.com", "ci.infra.dev.example.com")
}

func TestSyncLeavesTheParentOfASharedInfraZoneAlone(t *testing.T) {
	w := newWorld(t)
	w.dns.Infra.Parent = "example.com"
	w.dns.Zones["example.com"] = project.DNSZone{Provider: "gone"}
	w.dns.Providers["gone"] = project.DNSProvider{Driver: "absent", Credentials: "dns/gone.sops.yaml"}
	w.mustSync(t, true)
	wantLines(t, w.fake.Sets(t, "example.com"))
}

func TestSyncMakesTheDomainsZoneBesideAnAppZoneOfItsNameAtAnotherProvider(t *testing.T) {
	const writer = "ci-writer"
	w := withoutTheDomainsZone(t, "main")
	dnstest.Capabilities(t, "fake", "zones", "writer-grants")
	dnstest.Capabilities(t, "other", "zones")
	aws := w.fake.Separate(t, "other")
	w.dns.Zones["infra.example.com"] = project.DNSZone{Provider: "aws"}
	w.cluster.DNS.AppZones = []string{"infra.example.com"}
	w.cluster.DNS.Writers = map[string]string{"main": writer}

	want := "there is no zone infra.example.com at aws: make it there and delegate it from its parent, then run sync again"
	if _, err := w.sync(t, true); err == nil || err.Error() != want {
		t.Errorf("without the app zone: got  %v\nwant %s", err, want)
	}

	aws.AddZone(t, "infra.example.com")
	w.mustSync(t, true)
	wantLines(t, w.fake.Sets(t, "infra.example.com"),
		"_autark8s-ns-ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"_autark8s-zone.infra.example.com TXT heritage=autark8s",
		"ci.infra.example.com NS ns1.fake.test,ns2.fake.test")
	wantLines(t, w.fake.Read(t).Zones["infra.example.com"].Grants)
	wantLines(t, aws.Sets(t, "infra.example.com"))
}

func TestWantRefusesWhatNoCapabilityOrFallbackCovers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(w *world)
		want   string
	}{
		{"an app zone with a parent on a driver that can't make zones", func(w *world) { w.cluster.DNS.AppZones = []string{"dev.example.com"} },
			"dns.zones.dev.example.com has a parent, so autark8s makes it, and the driver of main can't make zones"},
		{"a writer on a driver that can't grant", func(w *world) {
			w.cluster.DNS.AppZones = []string{"wiki.example.org"}
			w.cluster.DNS.Writers = map[string]string{"aws": "arn:aws:iam::1:user/ci"}
		}, "dns.writers.aws: the driver of aws can't grant a writer its zones"},
		{"a writer for a provider the cluster doesn't write to", func(w *world) { w.cluster.DNS.Writers = map[string]string{"aws": "x"} },
			"dns.writers.aws: the cluster writes to no zone of aws"},
		{"an app zone the project doesn't state", func(w *world) { w.cluster.DNS.AppZones = []string{"nope.example.com"} },
			"dns.app_zones: nope.example.com is not in autark8s.yaml's dns.zones"},
		{"an API name outside the infra zone", func(w *world) { w.cluster.APIHostname = "k8s.example.com" },
			"api_hostname k8s.example.com is not below the cluster's infra zone ci.infra.example.com: give the cluster an api_hostname below it, or change dns.infra.zone in autark8s.yaml"},
		{"an app zone in a project that states no DNS", func(w *world) {
			w.dns = project.DNS{}
			w.cluster.DNS.AppZones = []string{"example.com"}
		}, "the cluster states dns.app_zones or dns.writers, and autark8s.yaml states no dns.providers"},
		{"a writer in a project that states no DNS", func(w *world) {
			w.dns = project.DNS{}
			w.cluster.DNS.Writers = map[string]string{"main": "x"}
		}, "the cluster states dns.app_zones or dns.writers, and autark8s.yaml states no dns.providers"},
		{"a cluster without a control plane", func(w *world) { w.cluster.Nodes = w.cluster.Nodes[2:] },
			"the cluster ci has no control plane, so its API name k8s.ci.infra.example.com has no address"},
		{"an API name too long to mark", func(w *world) { w.cluster.APIHostname = strings.Repeat("a", 49) + ".ci.infra.example.com" },
			"autark8s marks a name whose first label is at most 48 characters"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			tc.change(w)
			_, err := w.sync(t, false)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestSyncGrantsTheWriterEachZoneOnce(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones", "writer-grants")
	w.cluster.DNS.AppZones = []string{"dev.example.com"}
	w.cluster.DNS.Writers = map[string]string{"main": "writer-ci"}
	wantIn(t, w.mustSync(t, false),
		"dns: would grant writer-ci the right to write ci.infra.example.com",
		"dns: would grant writer-ci the right to write dev.example.com")
	w.mustSync(t, true)
	for _, zone := range []string{"ci.infra.example.com", "dev.example.com"} {
		if g := w.fake.Read(t).Zones[zone].Grants; !slices.Equal(g, []string{"writer-ci"}) {
			t.Errorf("%s grants %v", zone, g)
		}
	}
	wantIn(t, w.mustSync(t, true), "(the plan is empty)")
}

func TestAPlanWithOneThingLeftToMakeIsNotEmpty(t *testing.T) {
	const parent = "infra.example.com"
	for _, tc := range []struct {
		name string
		drop func(w *world, s dnstest.State)
		want string
	}{
		{"a grant", func(w *world, _ dnstest.State) { w.cluster.DNS.Writers = map[string]string{"main": "writer-ci"} },
			"dns: would grant writer-ci the right to write ci.infra.example.com\n"},
		{"a delegation", func(_ *world, s dnstest.State) { s.Zones[parent].Records = nil },
			"dns: would write ci.infra.example.com NS ns1.fake.test, ns2.fake.test in infra.example.com\n"},
		{"a record", func(w *world, _ dnstest.State) { w.cluster.Nodes = w.cluster.Nodes[1:] },
			"dns: would change k8s.ci.infra.example.com A 203.0.113.2 in ci.infra.example.com, from 203.0.113.1, 203.0.113.2\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			dnstest.Capabilities(t, "fake", "zones", "writer-grants")
			w.mustSync(t, true)
			s := w.fake.Read(t)
			tc.drop(w, s)
			w.fake.Write(t, s)
			if out := w.mustSync(t, false); out != tc.want {
				t.Errorf("got %q, want %q", out, tc.want)
			}
		})
	}
}

func TestSyncDelegatesAnAppZoneFromAParentAtAnotherProvider(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "other", "zones")
	w.dns.Infra.Zone, w.dns.Infra.Provider = "", ""
	w.dns.Zones["dev.example.com"] = project.DNSZone{Provider: "aws", Parent: "example.com"}
	w.cluster.DNS.AppZones = []string{"dev.example.com"}
	wantIn(t, w.mustSync(t, true), "dns: made the zone dev.example.com at aws\n")
	wantLines(t, w.fake.Sets(t, "example.com"),
		"_autark8s-ns-dev.example.com TXT heritage=autark8s,project",
		"dev.example.com NS ns1.fake.test,ns2.fake.test")
	for _, l := range w.fake.Read(t).Log {
		if strings.HasPrefix(l, "records-apply example.com ") && !strings.HasSuffix(l, "/autark8s-dns-fake records-apply") {
			t.Errorf("the parent is not written by its own provider's driver: %s", l)
		}
	}
}

func TestSyncWithoutAnInfraProviderNamesTheRecordsToMake(t *testing.T) {
	w := newWorld(t)
	w.dns.Infra.Provider = ""
	wantIn(t, w.mustSync(t, true), "dns: no dns.infra.provider: make k8s.ci.infra.example.com A 203.0.113.1, 203.0.113.2 yourself")
}

func TestOpenRefusesADriverThatIsNotInstalled(t *testing.T) {
	w := newWorld(t)
	t.Setenv("PATH", t.TempDir())
	w.dns.Providers["main"] = project.DNSProvider{Driver: "azure", Credentials: "dns/main.sops.yaml"}
	_, err := w.sync(t, false)
	if err == nil || !strings.Contains(err.Error(), "dns.providers.main: autark8s-dns-azure is not installed: pin it in mise.toml") {
		t.Fatalf("got %v", err)
	}
}

// stub puts a driver on PATH that answers version and capabilities with the texts.
func stub(t *testing.T, driver, version, capabilities string) {
	t.Helper()
	bin := t.TempDir()
	script := "#!/bin/sh\ncase $1 in version) echo '" + version + "' ;; *) echo '" + capabilities + "' ;; esac\n"
	tooltest.WriteProgram(t, filepath.Join(bin, dns.Executable(driver)), script)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestOpenRefusesADriverThatIsAnotherOneOrSpeaksAnotherProtocol(t *testing.T) {
	for version, want := range map[string]string{
		`{"driver": "azure", "driverVersion": "1.2.3", "protocols": ["` + sdk.Protocol + `"]}`: `autark8s-dns-acme says it is the driver "azure"`,
		`{"driver": "acme", "driverVersion": "1.2.3", "protocols": ["v9"]}`:                    "autark8s-dns-acme speaks ADI [v9], and autark8s speaks " + sdk.Protocol + ": pin a version of it that speaks " + sdk.Protocol,
	} {
		stub(t, "acme", version, "{}")
		env, err := tool.For(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := dns.Open(t.Context(), env, "main", project.DNSProvider{Driver: "acme"}); err == nil || err.Error() != want {
			t.Errorf("error %v, want %s", err, want)
		}
	}
}

func TestTwoClustersShareAnAppZoneAndItsParent(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	w.cluster.DNS.AppZones = []string{"dev.example.com"}
	w.mustSync(t, true)
	w.cluster.Name, w.cluster.APIHostname = "web", "k8s.web.infra.example.com"
	w.mustSync(t, true)
	wantLines(t, w.fake.Sets(t, "infra.example.com"),
		"_autark8s-ns-ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"_autark8s-ns-web.infra.example.com TXT heritage=autark8s,cluster=web",
		"ci.infra.example.com NS ns1.fake.test,ns2.fake.test",
		"web.infra.example.com NS ns1.fake.test,ns2.fake.test")
	wantLines(t, w.fake.Sets(t, "example.com"),
		"_autark8s-ns-dev.example.com TXT heritage=autark8s,project",
		"dev.example.com NS ns1.fake.test,ns2.fake.test")
}

func TestAClusterNamedProjectLeavesTheProjectsDelegationsAlone(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	w.cluster.DNS.AppZones = []string{"dev.example.com"}
	w.mustSync(t, true)

	w.cluster = topology.Cluster{Name: "project", APIHostname: "k8s.project.infra.example.com", Nodes: w.cluster.Nodes,
		DNS: topology.ClusterDNS{AppZones: []string{"example.com"}}}
	w.mustSync(t, true)
	wantLines(t, w.fake.Sets(t, "example.com"),
		"_autark8s-ns-dev.example.com TXT heritage=autark8s,project",
		"dev.example.com NS ns1.fake.test,ns2.fake.test")
}

func TestARecordWhoseWriteFailedKeepsItsMarker(t *testing.T) {
	w := newWorld(t)
	s := w.fake.Read(t)
	s.Refuse = []string{"k8s.ci.infra.example.com A"}
	w.fake.Write(t, s)
	if _, err := w.sync(t, true); err == nil {
		t.Fatal("the refused write succeeded")
	}
	wantLines(t, w.fake.Sets(t, "infra.example.com"), "_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci")

	s = w.fake.Read(t)
	s.Refuse = nil
	w.fake.Write(t, s)
	wantIn(t, w.mustSync(t, true), "dns: done: write k8s.ci.infra.example.com A")
	wantLines(t, w.fake.Sets(t, "infra.example.com"),
		"_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"k8s.ci.infra.example.com A 203.0.113.1,203.0.113.2")
}

func TestARecordWhoseDeleteFailedKeepsItsMarker(t *testing.T) {
	w := newWorld(t)
	w.mustSync(t, true)
	w.cluster.APIHostname = "api.ci.infra.example.com"
	s := w.fake.Read(t)
	s.Refuse = []string{"k8s.ci.infra.example.com A"}
	w.fake.Write(t, s)
	if _, err := w.sync(t, true); err == nil {
		t.Fatal("the refused delete succeeded")
	}
	wantLines(t, w.fake.Sets(t, "infra.example.com"),
		"_autark8s-a-api.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"api.ci.infra.example.com A 203.0.113.1,203.0.113.2",
		"k8s.ci.infra.example.com A 203.0.113.1,203.0.113.2")
}

func TestSyncNamesTheMarkerItDeletesWhenItsRecordIsGone(t *testing.T) {
	w := newWorld(t)
	w.mustSync(t, true)
	w.fake.Put(t, "infra.example.com", &adiv1.RecordSet{Name: "_autark8s-a-old.ci.infra.example.com", Type: "TXT", Ttl: 300, Values: []string{"heritage=autark8s,cluster=ci"}})
	const says = "delete the marker of old.ci.infra.example.com A, which is gone, from infra.example.com at main\n"
	wantIn(t, w.mustSync(t, false), "dns: would "+says)
	wantIn(t, w.mustSync(t, true), "dns: done: "+says)
	wantIn(t, w.mustSync(t, true), "(the plan is empty)")
}

func TestSyncDeletesOnlyTheMarkerOfARecordThatBecameAnAlias(t *testing.T) {
	w := newWorld(t)
	w.mustSync(t, true)
	before := w.fake.Sets(t, "infra.example.com")
	w.putMarked(t, "infra.example.com", "old.ci.infra.example.com")
	const says = "delete the marker of old.ci.infra.example.com A at main. The record stays: it is an alias or the like, so delete it there if nothing uses it\n"
	wantIn(t, w.mustSync(t, false), "dns: would "+says)
	wantIn(t, w.mustSync(t, true), "dns: done: "+says)
	wantLines(t, w.fake.Sets(t, "infra.example.com"), append(before, "old.ci.infra.example.com A ")...)
	wantIn(t, w.mustSync(t, true), "(the plan is empty)")
}

func TestSyncRefusesACNAMEAtTheAPIName(t *testing.T) {
	w := newWorld(t)
	w.fake.Put(t, "infra.example.com", &adiv1.RecordSet{Name: "k8s.ci.infra.example.com", Type: "CNAME", Ttl: 60, Values: []string{"elsewhere.example.net"}})
	_, err := w.sync(t, false)
	if err == nil || !strings.Contains(err.Error(), "k8s.ci.infra.example.com in infra.example.com is a CNAME") {
		t.Fatalf("got %v", err)
	}
}

func TestSyncSeesAForeignGrantWhateverItsCase(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones", "writer-grants")
	w.cluster.DNS.Writers = map[string]string{"main": "Writer-CI"}
	w.mustSync(t, true)
	s := w.fake.Read(t)
	z := s.Zones["ci.infra.example.com"]
	z.Grants = nil
	z.ForeignGrants = []string{"writer-ci"}
	w.fake.Write(t, s)
	wantIn(t, w.mustSync(t, true), "(the plan is empty)")
	after := w.fake.Read(t).Zones["ci.infra.example.com"]
	if len(after.Grants) != 0 || !slices.Equal(after.ForeignGrants, z.ForeignGrants) {
		t.Errorf("sync changed the writer grants to %v and foreign grants to %v", after.Grants, after.ForeignGrants)
	}
}

// wantSharedInfra wants the cluster t with its infra zone at bind, whose driver can't make zones, so the cluster's names
// sit under t.example.com in example.com itself, and the zones at the providers named in zones.
func wantSharedInfra(zones map[string]project.DNSZone) error {
	d := project.DNS{
		Providers: map[string]project.DNSProvider{"bind": {Driver: "fake"}, "aws": {Driver: "other"}},
		Zones:     zones,
	}
	d.Infra.Zone, d.Infra.Provider = "example.com", "bind"
	c := topology.Cluster{Name: "t", APIHostname: "k8s.t.example.com", Nodes: []topology.Node{{Host: "h1", ControlPlane: true}}}
	for name := range zones {
		c.DNS.AppZones = append(c.DNS.AppZones, name)
	}
	_, err := dns.Want(d, c, address, func(provider, capability string) bool { return provider == "aws" })
	return err
}

func TestAZoneUnderASharedInfraZoneAndAboveAnotherAtTheInfraProviderIsNotASandwich(t *testing.T) {
	err := wantSharedInfra(map[string]project.DNSZone{"ci.example.com": {Provider: "aws"}, "app.ci.example.com": {Provider: "bind"}})
	if err != nil {
		t.Errorf("a name in each zone is written once, to the right zone, yet: %v", err)
	}
}

func TestTwoProvidersHoldingTheSameNameAreRefused(t *testing.T) {
	for name, zones := range map[string]map[string]project.DNSZone{
		"a zone equal to the cluster's part of a shared infra zone": {"t.example.com": {Provider: "aws"}},
		"a zone equal to a shared infra zone":                       {"example.com": {Provider: "aws"}},
	} {
		err := wantSharedInfra(zones)
		if err == nil || !strings.Contains(err.Error(), "bind") || !strings.Contains(err.Error(), "aws") || !strings.Contains(err.Error(), "same name") {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestARecordIsNotWrittenWhenItsMarkerFails(t *testing.T) {
	w := newWorld(t)
	s := w.fake.Read(t)
	s.Refuse = []string{"_autark8s-a-k8s.ci.infra.example.com TXT"}
	w.fake.Write(t, s)
	if _, err := w.sync(t, true); err == nil {
		t.Fatal("the refused marker succeeded")
	}
	wantLines(t, w.fake.Sets(t, "infra.example.com"))
}

func TestAnAPINameTooLongToMarkIsAcceptedWhenNoProviderMakesItsRecord(t *testing.T) {
	w := newWorld(t)
	w.dns.Infra.Provider = ""
	w.cluster.APIHostname = strings.Repeat("a", 60) + ".ci.infra.example.com"
	wantIn(t, w.mustSync(t, true), "dns: no dns.infra.provider: make "+w.cluster.APIHostname+" A 203.0.113.1, 203.0.113.2 yourself")
}

func TestAZoneBetweenTwoZonesOfAnotherProviderIsRefusedAndNestingAtTwoProvidersIsNot(t *testing.T) {
	d := project.DNS{
		Providers: map[string]project.DNSProvider{"main": {Driver: "fake"}, "aws": {Driver: "other"}},
		Zones:     map[string]project.DNSZone{"example.com": {Provider: "aws"}, "ci.example.com": {Provider: "main"}, "dev.ci.example.com": {Provider: "aws"}},
	}
	want := func(zones ...string) error {
		c := topology.Cluster{Name: "t"}
		c.DNS.AppZones = zones
		_, err := dns.Want(d, c, address, func(string, string) bool { return true })
		return err
	}
	if err := want("example.com", "ci.example.com"); err != nil {
		t.Errorf("nesting at two providers is refused: %v", err)
	}
	if err := want("example.com", "ci.example.com", "dev.ci.example.com"); err == nil || !strings.Contains(err.Error(), "dev.ci.example.com is below ci.example.com at main, which is below example.com at aws") {
		t.Errorf("got %v", err)
	}
}
