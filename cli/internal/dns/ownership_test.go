// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns_test

import (
	"testing"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
)

func txt(name, value string) *adiv1.RecordSet {
	return &adiv1.RecordSet{Name: name, Type: "TXT", Ttl: 300, Values: []string{value}}
}

func TestTwins(t *testing.T) {
	v01 := "heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana"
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
			"a record whose twin exists still returns its twin",
			[]*adiv1.RecordSet{
				txt("a-grafana.ci.infra.example.com", v01),
				txt("_a-owner.grafana.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci-main"),
			},
			"_a-owner.grafana.ci.infra.example.com",
			"heritage=external-dns,external-dns/owner=ci-main,external-dns/resource=httproute/obs/grafana",
		},
		{
			"a wildcard gets the wildcard word",
			[]*adiv1.RecordSet{txt("a-*.apps.ci.infra.example.com", v01)},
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

func TestSyncCarriesV01RecordsIntoTheNewZone(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	for _, set := range []*adiv1.RecordSet{
		{Name: "k8s.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"203.0.113.1", "203.0.113.2"}},
		txt("a-k8s.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci"),
		{Name: "grafana.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.9"}},
		txt("a-grafana.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana"),
	} {
		w.fake.Put(t, "infra.example.com", set)
	}
	w.mustSync(t, true)
	wantLines(t, w.fake.Sets(t, "ci.infra.example.com"),
		"_a-owner.grafana.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=ci-main,external-dns/resource=httproute/obs/grafana",
		"_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"_autark8s-zone.ci.infra.example.com TXT heritage=autark8s",
		"grafana.ci.infra.example.com A 10.0.0.9",
		"k8s.ci.infra.example.com A 203.0.113.1,203.0.113.2")
	wantLines(t, w.fake.Sets(t, "infra.example.com"),
		"_autark8s-ns-ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"a-grafana.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana",
		"a-k8s.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=ci",
		"ci.infra.example.com NS ns1.fake.test,ns2.fake.test",
		"grafana.ci.infra.example.com A 10.0.0.9",
		"k8s.ci.infra.example.com A 203.0.113.1,203.0.113.2")
	wantIn(t, w.mustSync(t, true), "(the plan is empty)")
}

func TestSyncCarriesV01RecordsIntoAnExistingZone(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	// The child zone already exists, as after a run that made it and stopped before the copies were applied.
	w.fake.AddZone(t, "ci.infra.example.com")
	for _, set := range []*adiv1.RecordSet{
		{Name: "k8s.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"203.0.113.1", "203.0.113.2"}},
		txt("a-k8s.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci"),
		{Name: "grafana.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.9"}},
		txt("a-grafana.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana"),
	} {
		w.fake.Put(t, "infra.example.com", set)
	}
	w.mustSync(t, true)
	wantLines(t, w.fake.Sets(t, "ci.infra.example.com"),
		"_a-owner.grafana.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=ci-main,external-dns/resource=httproute/obs/grafana",
		"_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"grafana.ci.infra.example.com A 10.0.0.9",
		"k8s.ci.infra.example.com A 203.0.113.1,203.0.113.2")
}

func TestSyncRecoversAfterAFailedCopy(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	for _, set := range []*adiv1.RecordSet{
		{Name: "k8s.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"203.0.113.1", "203.0.113.2"}},
		txt("a-k8s.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci"),
		{Name: "grafana.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.9"}},
		txt("a-grafana.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana"),
	} {
		w.fake.Put(t, "infra.example.com", set)
	}
	// The first apply makes the zone, then fails on the copy of grafana, after the API record was written.
	s := w.fake.Read(t)
	s.Refuse = []string{"grafana.ci.infra.example.com A"}
	w.fake.Write(t, s)
	if _, err := w.sync(t, true); err == nil {
		t.Fatal("the refused copy succeeded")
	}
	// The retry reconciles the parent into the zone it already made.
	s = w.fake.Read(t)
	s.Refuse = nil
	w.fake.Write(t, s)
	w.mustSync(t, true)
	wantLines(t, w.fake.Sets(t, "ci.infra.example.com"),
		"_a-owner.grafana.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=ci-main,external-dns/resource=httproute/obs/grafana",
		"_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"_autark8s-zone.ci.infra.example.com TXT heritage=autark8s",
		"grafana.ci.infra.example.com A 10.0.0.9",
		"k8s.ci.infra.example.com A 203.0.113.1,203.0.113.2")
}
