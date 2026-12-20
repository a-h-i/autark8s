// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns_test

import (
	"slices"
	"strings"
	"testing"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
)

func txt(name, value string) *adiv1.RecordSet {
	return &adiv1.RecordSet{Name: name, Type: "TXT", Ttl: 300, Values: []string{value}}
}

// v01Ownership is a zone with v0.1 external-dns ownership TXT in several name forms, five of them the cluster ci's.
func v01Ownership() []*adiv1.RecordSet {
	return []*adiv1.RecordSet{
		{Name: "grafana.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.9"}},
		txt("a-grafana.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana"),
		{Name: "web.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.8"}},
		txt("extdns-a.web.ci.infra.example.com", `"heritage=external-dns,external-dns/owner=ci"`),
		txt("a-owner.web.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci"),
		{Name: "*.apps.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.7"}},
		txt("a-*.apps.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci"),
		txt("a-gone.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci"),
		txt("a-other.ci.infra.example.com", "heritage=external-dns,external-dns/owner=prod"),
		txt("_a-owner.new.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci-main"),
		txt("note.ci.infra.example.com", "heritage=external-dns-like,external-dns/owner=ci"),
	}
}

const v01Note = "dns: 5 TXT sets in ci.infra.example.com hold external-dns's ownership of the cluster ci, such as a-*.apps.ci.infra.example.com"

func TestSyncNotesV01OwnershipAndWritesOrDeletesNoneOfIt(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	w.fake.AddZone(t, "ci.infra.example.com")
	for _, set := range v01Ownership() {
		w.fake.Put(t, "ci.infra.example.com", set)
	}
	before := w.fake.Sets(t, "ci.infra.example.com")
	out := w.mustSync(t, false)
	wantIn(t, out, v01Note+`: the bridge's external-dns won't update or delete their records until they are handed over, as the runbook's step "Hand the cluster's external-dns records to the bridge's external-dns" says`)
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, " TXT in ") && !strings.Contains(line, "_autark8s-a-k8s") {
			t.Errorf("the dry run changes an ownership record: %s", line)
		}
	}
	w.mustSync(t, true)
	after := w.fake.Sets(t, "ci.infra.example.com")
	for _, line := range before {
		if !slices.Contains(after, line) {
			t.Errorf("sync changed or deleted %s: %v", line, after)
		}
	}
	if len(after) != len(before)+2 {
		t.Errorf("sync wrote more than the API's record and its marker: %v", after)
	}
	out = w.mustSync(t, true)
	wantIn(t, out, v01Note, "(the plan is empty)")
	if got := w.fake.Sets(t, "ci.infra.example.com"); !slices.Equal(got, after) {
		t.Errorf("a second sync changed the zone: %v", got)
	}
}

func TestSyncNotesNothingWithoutV01Ownership(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	w.fake.AddZone(t, "ci.infra.example.com")
	w.fake.Put(t, "ci.infra.example.com", txt("_a-owner.grafana.ci.infra.example.com", "heritage=external-dns,external-dns/owner=ci-main"))
	if out := w.mustSync(t, true); strings.Contains(out, "external-dns's ownership") {
		t.Errorf("a note for the bridge's own ownership:\n%s", out)
	}
}
