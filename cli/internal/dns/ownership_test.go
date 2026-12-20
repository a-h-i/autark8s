// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns_test

import (
	"slices"
	"strings"
	"testing"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

func txt(name, value string) *adiv1.RecordSet {
	return &adiv1.RecordSet{Name: name, Type: "TXT", Ttl: 300, Values: []string{value}}
}

func TestTwins(t *testing.T) {
	v01 := "heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana"
	grafana := &adiv1.RecordSet{Name: "grafana.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.9"}}
	for _, tc := range []struct {
		name      string
		listed    []*adiv1.RecordSet
		wantName  string
		wantValue string
	}{
		{
			"a v0.1 record gets its twin",
			[]*adiv1.RecordSet{
				{Name: "grafana.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.9"}},
				txt("a-grafana.ci.infra.example.com", v01),
			},
			"_a-owner.grafana.ci.infra.example.com",
			"heritage=external-dns,external-dns/owner=ci-main,external-dns/resource=httproute/obs/grafana",
		},
		{
			"another owner's record gets none",
			[]*adiv1.RecordSet{txt("a-grafana.ci.infra.example.com", "heritage=external-dns,external-dns/owner=prod")},
			"", "",
		},
		{
			"a v0.1 record that is gone gets none",
			[]*adiv1.RecordSet{txt("a-grafana.ci.infra.example.com", v01)},
			"", "",
		},
		{
			"a record whose twin exists still returns its twin",
			[]*adiv1.RecordSet{
				grafana,
				txt("a-grafana.ci.infra.example.com", v01),
				txt("_a-owner.grafana.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci-main"),
			},
			"_a-owner.grafana.ci.infra.example.com",
			"heritage=external-dns,external-dns/owner=ci-main,external-dns/resource=httproute/obs/grafana",
		},
		{
			"a value stored with its quotes gets an unquoted twin",
			[]*adiv1.RecordSet{grafana, txt("a-grafana.ci.infra.example.com", `"`+v01+`"`)},
			"_a-owner.grafana.ci.infra.example.com",
			"heritage=external-dns,external-dns/owner=ci-main,external-dns/resource=httproute/obs/grafana",
		},
		{
			"a quoted value with only its owner gets a twin",
			[]*adiv1.RecordSet{grafana, txt("a-grafana.ci.infra.example.com", `"heritage=external-dns,external-dns/owner=ci"`)},
			"_a-owner.grafana.ci.infra.example.com",
			"heritage=external-dns,external-dns/owner=ci-main",
		},
		{
			"another heritage that starts the same gets none",
			[]*adiv1.RecordSet{txt("a-grafana.ci.infra.example.com", "heritage=external-dns-old,external-dns/owner=ci")},
			"", "",
		},
		{
			"a name with an empty first label gets none",
			[]*adiv1.RecordSet{txt("a-.ci.infra.example.com", v01)},
			"", "",
		},
		{
			"a wildcard gets the wildcard word",
			[]*adiv1.RecordSet{
				{Name: "*.apps.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.9"}},
				txt("a-*.apps.ci.infra.example.com", v01),
			},
			"_a-owner._wildcard.apps.ci.infra.example.com",
			"heritage=external-dns,external-dns/owner=ci-main,external-dns/resource=httproute/obs/grafana",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := dns.Twins(tc.listed, "ci", "main")
			if tc.wantName == "" {
				if len(got) != 0 {
					t.Fatalf("got %v, want none", got)
				}
				return
			}
			if len(got) != 1 || got[0].Set.Name != tc.wantName || got[0].Set.Values[0] != tc.wantValue || got[0].Kind != "A" {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestSyncWritesTwinsInAZoneItTakesOver(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	w.fake.AddZone(t, "ci.infra.example.com")
	for _, set := range []*adiv1.RecordSet{
		{Name: "grafana.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.9"}},
		txt("a-grafana.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana"),
		{Name: "other.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.8"}},
		txt("a-other.ci.infra.example.com", "heritage=external-dns,external-dns/owner=prod"),
	} {
		w.fake.Put(t, "ci.infra.example.com", set)
	}
	wantIn(t, w.mustSync(t, false), "dns: would write _a-owner.grafana.ci.infra.example.com TXT in ci.infra.example.com")
	w.mustSync(t, true)
	wantLines(t, w.fake.Sets(t, "ci.infra.example.com"),
		"_a-owner.grafana.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=ci-main,external-dns/resource=httproute/obs/grafana",
		"_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"a-grafana.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana",
		"a-other.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=prod",
		"grafana.ci.infra.example.com A 10.0.0.9",
		"k8s.ci.infra.example.com A 203.0.113.1,203.0.113.2",
		"other.ci.infra.example.com A 10.0.0.8")
	wantIn(t, w.mustSync(t, true), "(the plan is empty)")
}

func TestSyncLeavesATwinNameAnotherOwnerHolds(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	w.fake.AddZone(t, "ci.infra.example.com")
	for _, set := range []*adiv1.RecordSet{
		{Name: "grafana.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.9"}},
		txt("a-grafana.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci"),
		txt("_a-owner.grafana.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci-old"),
	} {
		w.fake.Put(t, "ci.infra.example.com", set)
	}
	wantIn(t, w.mustSync(t, false), "_a-owner.grafana.ci.infra.example.com TXT in ci.infra.example.com holds heritage=external-dns,external-dns/owner=ci-old, not ci-main's ownership")
	w.mustSync(t, true)
	wantIn(t, strings.Join(w.fake.Sets(t, "ci.infra.example.com"), "\n"), "_a-owner.grafana.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=ci-old")
}

func TestSyncWritesEachTwinOnceWhenTheInfraZoneIsAlsoAnAppZone(t *testing.T) {
	w := newWorld(t)
	w.dns.Zones["infra.example.com"] = project.DNSZone{Provider: "main"}
	w.cluster.DNS.AppZones = []string{"infra.example.com"}
	for _, set := range []*adiv1.RecordSet{
		{Name: "grafana.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.9"}},
		txt("a-grafana.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci"),
		txt("a-k8s.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci"),
	} {
		w.fake.Put(t, "infra.example.com", set)
	}
	out := w.mustSync(t, false)
	if n := strings.Count(out, "write _a-owner.grafana.ci.infra.example.com TXT in infra.example.com"); n != 1 {
		t.Fatalf("the twin is planned %d times:\n%s", n, out)
	}
	w.mustSync(t, true)
	wantLines(t, w.fake.Sets(t, "infra.example.com"),
		"_a-owner.grafana.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=ci-main",
		"_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"a-grafana.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=ci",
		"grafana.ci.infra.example.com A 10.0.0.9",
		"k8s.ci.infra.example.com A 203.0.113.1,203.0.113.2")
	wantIn(t, w.mustSync(t, true), "(the plan is empty)")
}

func TestSyncDeletesTheClustersV01OwnershipOfARecordThatIsGone(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	w.fake.AddZone(t, "ci.infra.example.com")
	for _, set := range []*adiv1.RecordSet{
		txt("a-grafana.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana"),
		txt("cname-docs.ci.infra.example.com", `"heritage=external-dns,external-dns/owner=ci"`),
		txt("a-other.ci.infra.example.com", "heritage=external-dns,external-dns/owner=prod"),
		txt("a-old.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci-main"),
		{Name: "a-mixed.ci.infra.example.com", Type: "TXT", Ttl: 300, Values: []string{"heritage=external-dns,external-dns/owner=ci", "kept by hand"}},
		{Name: "web.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.8"}},
		txt("a-web.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci"),
	} {
		w.fake.Put(t, "ci.infra.example.com", set)
	}
	out := w.mustSync(t, false)
	wantIn(t, out,
		"dns: would delete a-grafana.ci.infra.example.com TXT in ci.infra.example.com: v0.1's ownership record of grafana.ci.infra.example.com A, which is gone",
		"dns: would delete cname-docs.ci.infra.example.com TXT in ci.infra.example.com: v0.1's ownership record of docs.ci.infra.example.com CNAME, which is gone",
		"dns: would write _a-owner.web.ci.infra.example.com TXT in ci.infra.example.com")
	if strings.Contains(out, "_a-owner.grafana") || strings.Contains(out, "a-other") || strings.Contains(out, "a-old") || strings.Contains(out, "a-mixed") {
		t.Errorf("the dry run touches what it should leave:\n%s", out)
	}
	w.mustSync(t, true)
	wantLines(t, w.fake.Sets(t, "ci.infra.example.com"),
		"_a-owner.web.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=ci-main",
		"_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"a-mixed.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=ci,kept by hand",
		"a-old.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=ci-main",
		"a-other.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=prod",
		"a-web.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=ci",
		"k8s.ci.infra.example.com A 203.0.113.1,203.0.113.2",
		"web.ci.infra.example.com A 10.0.0.8")
	wantIn(t, w.mustSync(t, true), "(the plan is empty)")
}

func TestSyncNotesOwnershipRecordsUnderAPrefixItDoesntRead(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	w.fake.AddZone(t, "ci.infra.example.com")
	for _, set := range []*adiv1.RecordSet{
		{Name: "grafana.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.9"}},
		txt("extdns-a.grafana.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana"),
		txt("extdns-a.wildcard.apps.ci.infra.example.com", `"heritage=external-dns,external-dns/owner=ci"`),
		txt("extdns-a.other.ci.infra.example.com", "heritage=external-dns,external-dns/owner=prod"),
		txt("extdns-a.new.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci-main"),
	} {
		w.fake.Put(t, "ci.infra.example.com", set)
	}
	note := "dns: 2 TXT sets in ci.infra.example.com hold external-dns's ownership of the cluster ci under a name sync doesn't read as v0.1's without doubt, such as extdns-a.grafana.ci.infra.example.com: sync writes no ownership record for them; hand them over as the runbook's step \"Hand over by hand what an external-dns with its own txtPrefix made\" says"
	out := w.mustSync(t, false)
	wantIn(t, out, note)
	if strings.Contains(out, "extdns-a.grafana.ci.infra.example.com TXT") {
		t.Errorf("the dry run changes the set:\n%s", out)
	}
	w.mustSync(t, true)
	before := w.fake.Sets(t, "ci.infra.example.com")
	out = w.mustSync(t, true)
	wantIn(t, out, note, "(the plan is empty)")
	if got := w.fake.Sets(t, "ci.infra.example.com"); !slices.Equal(got, before) {
		t.Errorf("a second sync changed the zone: %v", got)
	}
}

func TestSyncNotesNothingForV01sOwnForm(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	w.fake.AddZone(t, "ci.infra.example.com")
	w.fake.Put(t, "ci.infra.example.com", &adiv1.RecordSet{Name: "grafana.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.9"}})
	w.fake.Put(t, "ci.infra.example.com", txt("a-grafana.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci"))
	w.mustSync(t, true)
	if out := w.mustSync(t, true); strings.Contains(out, "doesn't read as v0.1's") {
		t.Errorf("a note for v0.1's own form or the twin:\n%s", out)
	}
}

func TestSyncLeavesAndNotesV01OwnershipItCannotReadWithoutDoubt(t *testing.T) {
	for _, tc := range []struct {
		name   string
		record *adiv1.RecordSet
		owner  string
	}{
		{
			"a wildcard replacement",
			&adiv1.RecordSet{Name: "*.apps.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.9"}},
			"a-wildcard.apps.ci.infra.example.com",
		},
		{
			"a prefix that starts with a type",
			&adiv1.RecordSet{Name: "grafana.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.9"}},
			"txt-a-grafana.ci.infra.example.com",
		},
		{
			"a wildcard whose record is gone",
			nil,
			"a-*.web.ci.infra.example.com",
		},
		{
			"a suffix",
			&adiv1.RecordSet{Name: "grafana.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.9"}},
			"a-grafana-old.ci.infra.example.com",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			dnstest.Capabilities(t, "fake", "zones")
			w.fake.AddZone(t, "ci.infra.example.com")
			if tc.record != nil {
				w.fake.Put(t, "ci.infra.example.com", tc.record)
			}
			w.fake.Put(t, "ci.infra.example.com", txt(tc.owner, "heritage=external-dns,external-dns/owner=ci"))
			note := "dns: 1 TXT set in ci.infra.example.com holds external-dns's ownership of the cluster ci under a name sync doesn't read as v0.1's without doubt, such as " + tc.owner
			out := w.mustSync(t, false)
			wantIn(t, out, note)
			if strings.Contains(out, "delete "+tc.owner) {
				t.Errorf("the dry run deletes an ownership record it cannot read without doubt:\n%s", out)
			}
			w.mustSync(t, true)
			before := w.fake.Sets(t, "ci.infra.example.com")
			if !slices.ContainsFunc(before, func(line string) bool { return strings.HasPrefix(line, tc.owner+" TXT") }) {
				t.Fatalf("sync deleted %s: %v", tc.owner, before)
			}
			out = w.mustSync(t, true)
			wantIn(t, out, note, "(the plan is empty)")
			if got := w.fake.Sets(t, "ci.infra.example.com"); !slices.Equal(got, before) {
				t.Errorf("a second sync changed the zone: %v", got)
			}
		})
	}
}
