// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns_test

import (
	"testing"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
)

// seedV01 puts a v0.1 cluster's records, owned by ci, in the parent zone.
func seedV01(t *testing.T, w *world) {
	t.Helper()
	for _, set := range []*adiv1.RecordSet{
		{Name: "k8s.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"203.0.113.1", "203.0.113.2"}},
		txt("a-k8s.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci"),
		{Name: "grafana.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.9"}},
		txt("a-grafana.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana"),
	} {
		w.fake.Put(t, "infra.example.com", set)
	}
}

func TestSyncCopiesARecordWhoseTwinWasAlreadyWritten(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	w.fake.AddZone(t, "ci.infra.example.com")
	w.fake.Put(t, "ci.infra.example.com", txt("_a-owner.grafana.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci-main,external-dns/resource=httproute/obs/grafana"))
	seedV01(t, w)
	w.mustSync(t, true)
	wantLines(t, w.fake.Sets(t, "ci.infra.example.com"),
		"_a-owner.grafana.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=ci-main,external-dns/resource=httproute/obs/grafana",
		"_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"grafana.ci.infra.example.com A 10.0.0.9",
		"k8s.ci.infra.example.com A 203.0.113.1,203.0.113.2")
}

func TestSyncCarriesAParentChangeBeforeTheDelegation(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	w.fake.AddZone(t, "ci.infra.example.com")
	seedV01(t, w)
	// The first apply fails on the copy, before the delegation is written.
	s := w.fake.Read(t)
	s.Refuse = []string{"grafana.ci.infra.example.com A"}
	w.fake.Write(t, s)
	if _, err := w.sync(t, true); err == nil {
		t.Fatal("the refused copy succeeded")
	}
	// v0.1's external-dns changes grafana before the delegation is written.
	w.fake.Put(t, "infra.example.com", &adiv1.RecordSet{Name: "grafana.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.10"}})
	s = w.fake.Read(t)
	s.Refuse = nil
	w.fake.Write(t, s)
	w.mustSync(t, true)
	wantLines(t, w.fake.Sets(t, "ci.infra.example.com"),
		"_a-owner.grafana.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=ci-main,external-dns/resource=httproute/obs/grafana",
		"_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"grafana.ci.infra.example.com A 10.0.0.10",
		"k8s.ci.infra.example.com A 203.0.113.1,203.0.113.2")
}

func TestSyncIgnoresTheParentAfterTheDelegation(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	w.fake.AddZone(t, "ci.infra.example.com")
	seedV01(t, w)
	w.mustSync(t, true)
	// v0.1's external-dns changes grafana after the delegation is written.
	w.fake.Put(t, "infra.example.com", &adiv1.RecordSet{Name: "grafana.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.10"}})
	wantIn(t, w.mustSync(t, true), "the parent infra.example.com still holds grafana.ci.infra.example.com A, under the delegated ci.infra.example.com: it is left behind")
	wantLines(t, w.fake.Sets(t, "ci.infra.example.com"),
		"_a-owner.grafana.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=ci-main,external-dns/resource=httproute/obs/grafana",
		"_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"grafana.ci.infra.example.com A 10.0.0.9",
		"k8s.ci.infra.example.com A 203.0.113.1,203.0.113.2")
}

func TestSyncDoesNotResurrectARecordDeletedAfterTheDelegation(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	w.fake.AddZone(t, "ci.infra.example.com")
	seedV01(t, w)
	w.mustSync(t, true)
	// The bridge deletes the removed route's record and its twin.
	w.fake.Delete(t, "ci.infra.example.com", &adiv1.RecordSet{Name: "grafana.ci.infra.example.com", Type: "A"})
	w.fake.Delete(t, "ci.infra.example.com", &adiv1.RecordSet{Name: "_a-owner.grafana.ci.infra.example.com", Type: "TXT"})
	w.mustSync(t, true)
	wantLines(t, w.fake.Sets(t, "ci.infra.example.com"),
		"_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"k8s.ci.infra.example.com A 203.0.113.1,203.0.113.2")
}
