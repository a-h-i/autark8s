// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns_test

import (
	"bytes"
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

const (
	makeInfra     = "make a zone: ci.infra.example.com at main"
	writeAPI      = "write a record: k8s.ci.infra.example.com A in ci.infra.example.com at main"
	delegateInfra = "delegate a zone: ci.infra.example.com at main"
	grantInfra    = "grant a zone: ci.infra.example.com at main"
	makeDev       = "make a zone: dev.example.com at main"
	delegateDev   = "delegate a zone: dev.example.com at main"
	grantDev      = "grant a zone: dev.example.com at main"
	makeShop      = "make a zone: shop.example.com at main"
	delegateShop  = "delegate a zone: shop.example.com at main"
	grantShop     = "grant a zone: shop.example.com at main"
	makeEU        = "make a zone: eu.dev.example.com at main"
	delegateEU    = "delegate a zone: eu.dev.example.com at main"
	grantEU       = "grant a zone: eu.dev.example.com at main"
)

// newZones is a world whose cluster has every zone still to make, one of them below another.
func newZones(t *testing.T) *world {
	t.Helper()
	w := newWorld(t)
	dnstest.Capabilities(t, "fake", "zones", "writer-grants")
	w.dns.Zones["shop.example.com"] = project.DNSZone{Provider: "main", Parent: "example.com"}
	w.dns.Zones["eu.dev.example.com"] = project.DNSZone{Provider: "main", Parent: "dev.example.com"}
	w.cluster.DNS.AppZones = []string{"dev.example.com", "shop.example.com", "eu.dev.example.com"}
	w.cluster.DNS.Writers = map[string]string{"main": "writer-ci"}
	return w
}

// refuse makes the fake refuse a change of these sets, each "<name> <type>", and of no other.
func (w *world) refuse(t *testing.T, sets ...string) {
	t.Helper()
	s := w.fake.Read(t)
	s.Refuse = sets
	w.fake.Write(t, s)
}

// putMarked puts a set of the cluster ci in the zone, with its marker.
func (w *world) putMarked(t *testing.T, zone, name string, values ...string) {
	t.Helper()
	w.fake.Put(t, zone, &adiv1.RecordSet{Name: "_autark8s-a-" + name, Type: "TXT", Ttl: 300, Values: []string{"heritage=autark8s,cluster=ci"}})
	w.fake.Put(t, zone, &adiv1.RecordSet{Name: name, Type: "A", Ttl: 300, Values: values})
}

func ids(actions []dns.Action) []string {
	var all []string
	for _, a := range actions {
		all = append(all, a.ID)
	}
	return all
}

// run applies each action whose needs are made, as a sync that goes on after a failure, and gives how those left ended.
func run(t *testing.T, actions []dns.Action) (failed, held []string, out string) {
	t.Helper()
	var printed bytes.Buffer
	for _, a := range actions {
		left := slices.Concat(failed, held)
		if slices.ContainsFunc(a.Needs, func(id string) bool { return slices.Contains(left, id) }) {
			held = append(held, a.ID)
		} else if err := a.Apply(context.Background(), &printed); err != nil {
			failed = append(failed, a.ID)
		}
	}
	return failed, held, printed.String()
}

func TestEachActionNamesWhatItWaitsFor(t *testing.T) {
	type needs struct {
		id    string
		needs []string
	}
	const deleteOld = "delete a record: old.ci.infra.example.com A in ci.infra.example.com at main"
	for name, tc := range map[string]struct {
		world func(t *testing.T) *world
		want  []needs
	}{
		"everything to make": {newZones, []needs{
			{makeInfra, nil},
			{writeAPI, []string{makeInfra}},
			{delegateInfra, []string{makeInfra, writeAPI}},
			{grantInfra, []string{makeInfra}},
			{makeDev, nil},
			{delegateDev, []string{makeDev}},
			{grantDev, []string{makeDev}},
			{makeShop, nil},
			{delegateShop, []string{makeShop}},
			{grantShop, []string{makeShop}},
			{makeEU, []string{makeDev}},
			{delegateEU, []string{makeEU, makeDev, delegateDev}},
			{grantEU, []string{makeEU}},
		}},
		"the domain's zone to make": {func(t *testing.T) *world {
			w := withoutTheDomainsZone(t, "main")
			dnstest.Capabilities(t, "fake", "zones")
			w.dns.Zones["infra.example.com"] = project.DNSZone{Provider: "main"}
			w.dns.Zones["shop.infra.example.com"] = project.DNSZone{Provider: "main", Parent: "infra.example.com"}
			w.dns.Zones["eu.shop.infra.example.com"] = project.DNSZone{Provider: "main", Parent: "shop.infra.example.com"}
			w.cluster.DNS.AppZones = []string{"shop.infra.example.com", "eu.shop.infra.example.com"}
			return w
		}, []needs{
			{"make a zone: infra.example.com at main", nil},
			{"delegate a zone: infra.example.com at main", []string{"make a zone: infra.example.com at main"}},
			{makeInfra, []string{"make a zone: infra.example.com at main"}},
			{writeAPI, []string{makeInfra}},
			{delegateInfra, []string{makeInfra, writeAPI, "make a zone: infra.example.com at main", "delegate a zone: infra.example.com at main"}},
			{"make a zone: shop.infra.example.com at main", []string{"make a zone: infra.example.com at main"}},
			{"delegate a zone: shop.infra.example.com at main", []string{"make a zone: shop.infra.example.com at main", "make a zone: infra.example.com at main", "delegate a zone: infra.example.com at main"}},
			{"make a zone: eu.shop.infra.example.com at main", []string{"make a zone: shop.infra.example.com at main"}},
			{"delegate a zone: eu.shop.infra.example.com at main", []string{"make a zone: eu.shop.infra.example.com at main", "make a zone: shop.infra.example.com at main", "delegate a zone: shop.infra.example.com at main"}},
		}},
		"a zone in place between a new one and the domain's zone to delegate": {func(t *testing.T) *world {
			w := withoutTheDomainsZone(t, "main")
			dnstest.Capabilities(t, "fake", "zones")
			w.dns.Zones["infra.example.com"] = project.DNSZone{Provider: "main"}
			w.dns.Zones["shop.infra.example.com"] = project.DNSZone{Provider: "main", Parent: "infra.example.com"}
			w.dns.Zones["eu.shop.infra.example.com"] = project.DNSZone{Provider: "main", Parent: "shop.infra.example.com"}
			w.cluster.DNS.AppZones = []string{"shop.infra.example.com"}
			w.mustSync(t, true)
			s := w.fake.Read(t)
			s.Zones["example.com"].Records = nil
			w.fake.Write(t, s)
			w.putMarked(t, "ci.infra.example.com", "old.ci.infra.example.com", "198.51.100.7")
			w.cluster.DNS.AppZones = []string{"shop.infra.example.com", "eu.shop.infra.example.com"}
			return w
		}, []needs{
			{"delegate a zone: infra.example.com at main", nil},
			{"make a zone: eu.shop.infra.example.com at main", nil},
			{"delegate a zone: eu.shop.infra.example.com at main", []string{"make a zone: eu.shop.infra.example.com at main", "delegate a zone: infra.example.com at main"}},
			{deleteOld, []string{"delegate a zone: infra.example.com at main"}},
		}},
		"a zone above the cluster's own that is delegated after it": {func(t *testing.T) *world {
			w := newWorld(t)
			dnstest.Capabilities(t, "fake", "zones")
			w.dns.Zones["infra.example.com"] = project.DNSZone{Provider: "main", Parent: "example.com"}
			w.cluster.DNS.AppZones = []string{"infra.example.com"}
			return w
		}, []needs{
			{makeInfra, nil},
			{writeAPI, []string{makeInfra}},
			{delegateInfra, []string{makeInfra, writeAPI, "delegate a zone: infra.example.com at main"}},
			{"delegate a zone: infra.example.com at main", nil},
		}},
		"a record to change and one to delete": {func(t *testing.T) *world {
			w := newZones(t)
			w.mustSync(t, true)
			w.cluster.Nodes = w.cluster.Nodes[1:]
			w.putMarked(t, "ci.infra.example.com", "old.ci.infra.example.com", "198.51.100.7")
			return w
		}, []needs{
			{"change addresses: k8s.ci.infra.example.com A in ci.infra.example.com at main", nil},
			{deleteOld, []string{"change addresses: k8s.ci.infra.example.com A in ci.infra.example.com at main"}},
		}},
		"a record to delete that an app zone does not replace": {func(t *testing.T) *world {
			w := newZones(t)
			w.cluster.DNS.AppZones = nil
			w.mustSync(t, true)
			w.cluster.DNS.AppZones = []string{"dev.example.com"}
			w.putMarked(t, "ci.infra.example.com", "old.ci.infra.example.com", "198.51.100.7")
			return w
		}, []needs{
			{makeDev, nil},
			{delegateDev, []string{makeDev}},
			{grantDev, []string{makeDev}},
			{deleteOld, nil},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			var got []needs
			for _, a := range tc.world(t).plan(t).Actions() {
				var waits []string
				waits = append(waits, a.Needs...)
				got = append(got, needs{a.ID, waits})
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got\n%+v\nwant\n%+v", got, tc.want)
			}
		})
	}
}

func TestTheClustersOwnZoneThatIsAnAppZoneTooIsPlannedOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		capabilities []string
		zone         string
		stated       project.DNSZone
		// made is whether the DNS is made before the writer and the app zone are stated.
		made bool
		want []string
	}{
		"a zone in place": {[]string{"zones", "writer-grants"}, "ci.infra.example.com", project.DNSZone{Provider: "main"}, true, []string{grantInfra}},
		"a zone to make": {[]string{"zones", "writer-grants"}, "ci.infra.example.com", project.DNSZone{Provider: "main", Parent: "infra.example.com"}, false,
			[]string{makeInfra, writeAPI, delegateInfra, grantInfra}},
		"the infra zone, with a driver that can't make zones": {[]string{"writer-grants"}, "infra.example.com", project.DNSZone{Provider: "main"}, true,
			[]string{"grant a zone: infra.example.com at main"}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			dnstest.Capabilities(t, "fake", tc.capabilities...)
			if tc.made {
				w.mustSync(t, true)
			}
			if tc.zone != "infra.example.com" {
				w.dns.Zones["infra.example.com"] = project.DNSZone{Provider: "main"}
			}
			w.dns.Zones[tc.zone] = tc.stated
			w.cluster.DNS.AppZones = []string{tc.zone}
			w.cluster.DNS.Writers = map[string]string{"main": "writer-ci"}
			wantLines(t, ids(w.plan(t).Actions()), tc.want...)
			w.mustSync(t, true)
			wantLines(t, w.fake.Read(t).Zones[tc.zone].Grants, "writer-ci")
			wantLines(t, ids(w.plan(t).Actions()))
		})
	}
}

func TestAnActionKeepsItsIDOnceOthersAreDone(t *testing.T) {
	w := newZones(t)
	w.putMarked(t, "infra.example.com", "old.ci.infra.example.com", "198.51.100.7")
	left := ids(w.plan(t).Actions())
	for len(left) > 0 {
		actions := w.plan(t).Actions()
		wantLines(t, ids(actions), left...)
		if err := actions[0].Apply(context.Background(), &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		left = left[1:]
	}
	wantLines(t, ids(w.plan(t).Actions()))
}

func TestAnActionThatFailsHoldsOnlyWhatNeedsIt(t *testing.T) {
	old := "delete a record: old.ci.infra.example.com A in infra.example.com at main"
	for name, tc := range map[string]struct {
		refused      string
		failed, held []string
	}{
		"a zone that is not made":      {"_autark8s-zone.dev.example.com TXT", []string{makeDev}, []string{delegateDev, grantDev, makeEU, delegateEU, grantEU}},
		"a zone that is not delegated": {"dev.example.com NS", []string{delegateDev}, []string{delegateEU}},
		"the API's record":             {"k8s.ci.infra.example.com A", []string{writeAPI}, []string{delegateInfra, old}},
		"a delete":                     {"old.ci.infra.example.com A", []string{old}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			w := newZones(t)
			w.putMarked(t, "infra.example.com", "old.ci.infra.example.com", "198.51.100.7")
			w.refuse(t, tc.refused)
			all := w.plan(t).Actions()
			failed, held, out := run(t, all)
			wantLines(t, failed, tc.failed...)
			wantLines(t, held, tc.held...)
			if done := strings.Count(out, "\n"); done != len(all)-len(failed)-len(held) {
				t.Errorf("%d lines for %d actions, %d failed and %d held:\n%s", done, len(all), len(failed), len(held), out)
			}

			w.refuse(t)
			if tc.refused == "_autark8s-zone.dev.example.com TXT" {
				// The zone is there, so its making is no longer in the plan.
				failed = nil
			}
			left := ids(w.plan(t).Actions())
			wantLines(t, slices.Sorted(slices.Values(left)), slices.Sorted(slices.Values(slices.Concat(failed, held)))...)
			if failed, held, _ := run(t, w.plan(t).Actions()); len(failed)+len(held) > 0 {
				t.Errorf("the next run failed %q and held %q", failed, held)
			}
			wantLines(t, ids(w.plan(t).Actions()))
		})
	}
}

func TestARecordWhoseDeleteFailedKeepsItsMarkerAndTheOtherDeletesGoOn(t *testing.T) {
	w := newWorld(t)
	w.mustSync(t, true)
	w.putMarked(t, "infra.example.com", "a.ci.infra.example.com", "198.51.100.7")
	w.putMarked(t, "infra.example.com", "b.ci.infra.example.com", "198.51.100.8")
	w.refuse(t, "a.ci.infra.example.com A")
	failed, _, out := run(t, w.plan(t).Actions())
	wantLines(t, failed, "delete a record: a.ci.infra.example.com A in infra.example.com at main")
	if want := "dns: done: delete b.ci.infra.example.com A 198.51.100.8 from infra.example.com at main\n"; out != want {
		t.Errorf("got %q, want %q", out, want)
	}
	wantLines(t, w.fake.Sets(t, "infra.example.com"),
		"_autark8s-a-a.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"a.ci.infra.example.com A 198.51.100.7",
		"k8s.ci.infra.example.com A 203.0.113.1,203.0.113.2")
}

func TestAZoneIsNotDelegatedBeforeItIsMade(t *testing.T) {
	w := newZones(t)
	actions := w.plan(t).Actions()
	at := slices.IndexFunc(actions, func(a dns.Action) bool { return a.ID == delegateDev })
	err := actions[at].Apply(context.Background(), &bytes.Buffer{})
	if err == nil || err.Error() != "the zone dev.example.com is not made yet, so example.com can't delegate it" {
		t.Errorf("got %v", err)
	}
	wantLines(t, w.fake.Sets(t, "example.com"))
}

func TestANoteIsAWarningWhereTheOperatorHasSomethingToDo(t *testing.T) {
	for name, tc := range map[string]struct {
		plan func(t *testing.T, w *world) dns.Plan
		want []dns.Note
	}{
		"a server that won't say what it holds": {func(t *testing.T, w *world) dns.Plan {
			w.refuse(t, "records-list ci.infra.example.com")
			return w.plan(t)
		}, []dns.Note{
			{Text: "main wouldn't say whether it holds a zone ci.infra.example.com, which would hide the cluster's records: make sure it doesn't", Warning: true},
			{Text: "the driver of main can't make zones: the cluster's records go into infra.example.com, under ci.infra.example.com, and its writer can write all of infra.example.com"},
		}},
		"a record to make by hand": {func(t *testing.T, w *world) dns.Plan {
			w.dns.Infra.Provider = ""
			return w.plan(t)
		}, []dns.Note{{Text: "no dns.infra.provider: make k8s.ci.infra.example.com A 203.0.113.1, 203.0.113.2 yourself", Warning: true}}},
		"a record that a file makes": {func(t *testing.T, w *world) dns.Plan {
			w.dns.Infra.Provider = ""
			return w.plan(t).HeldBy("dns.tf")
		}, []dns.Note{{Text: "no dns.infra.provider: dns.tf makes k8s.ci.infra.example.com A 203.0.113.1, 203.0.113.2"}}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := tc.plan(t, newWorld(t)).Notes(); !slices.Equal(got, tc.want) {
				t.Errorf("got\n%+v\nwant\n%+v", got, tc.want)
			}
		})
	}
}
