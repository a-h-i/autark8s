// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns_test

import (
	"strings"
	"testing"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
)

func TestSyncMarksAnUnmarkedRecordItWants(t *testing.T) {
	w := newWorld(t)
	w.fake.Put(t, "infra.example.com", &adiv1.RecordSet{Name: "k8s.ci.infra.example.com", Type: "A", Ttl: 60, Values: []string{"203.0.113.2", "203.0.113.1"}})
	wantIn(t, w.mustSync(t, false), "dns: would mark k8s.ci.infra.example.com A 203.0.113.1, 203.0.113.2 in infra.example.com as the cluster ci's: it exists, unmarked")
	w.mustSync(t, true)
	wantLines(t, w.fake.Sets(t, "infra.example.com"),
		"_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"k8s.ci.infra.example.com A 203.0.113.1,203.0.113.2")
	wantIn(t, w.mustSync(t, true), "(the plan is empty)")
}

func TestSyncRefusesAnUnmarkedRecordWithOtherValuesNamingBoth(t *testing.T) {
	w := newWorld(t)
	w.fake.Put(t, "infra.example.com", &adiv1.RecordSet{Name: "k8s.ci.infra.example.com", Type: "A", Ttl: 60, Values: []string{"198.51.100.7"}})
	_, err := w.sync(t, false)
	if err == nil || !strings.Contains(err.Error(), "it holds 198.51.100.7, and autark8s wants 203.0.113.1, 203.0.113.2") {
		t.Fatalf("got %v", err)
	}
}

func TestSyncNotesAZoneItDidNotMake(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	w.fake.AddZone(t, "ci.infra.example.com")
	wantIn(t, w.mustSync(t, false), "the zone ci.infra.example.com exists and autark8s didn't make it: it writes its records there, and never deletes the zone")
	w.mustSync(t, true)
	for _, set := range w.fake.Sets(t, "ci.infra.example.com") {
		if strings.Contains(set, "_autark8s-zone.") {
			t.Errorf("a taken-over zone got a zone marker: %s", set)
		}
	}
}

func TestSyncSaysNothingOfTheOwnerOfAZoneItMakesOrMade(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	for _, when := range []string{"before", "after"} {
		if out := w.mustSync(t, true); strings.Contains(out, "didn't make it") {
			t.Errorf("%s it is made, sync calls the zone someone else's:\n%s", when, out)
		}
	}
}

func TestSyncMarksAnUnmarkedDelegationWithTheZonesNameServers(t *testing.T) {
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones")
	w.fake.AddZone(t, "ci.infra.example.com")
	w.fake.Put(t, "infra.example.com", &adiv1.RecordSet{Name: "ci.infra.example.com", Type: "NS", Ttl: 60, Values: []string{"ns1.fake.test", "ns2.fake.test"}})
	wantIn(t, w.mustSync(t, false), "dns: would mark ci.infra.example.com NS ns1.fake.test, ns2.fake.test in infra.example.com as the cluster ci's: it exists, unmarked")
	w.mustSync(t, true)
	wantLines(t, w.fake.Sets(t, "infra.example.com"),
		"_autark8s-ns-ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"ci.infra.example.com NS ns1.fake.test,ns2.fake.test")
	wantIn(t, w.mustSync(t, true), "(the plan is empty)")
}
