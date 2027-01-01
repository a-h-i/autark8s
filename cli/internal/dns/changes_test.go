// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns_test

import (
	"context"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// delegatedFrom is where a printed delegation names the parent zone, which a Change does not hold.
var delegatedFrom = regexp.MustCompile(`^(delegate \S+) from \S+|^((?:write|change|mark) \S+ NS .*) in [^\s,]+`)

// printed is the line Print has for a change, without its owner, the parent of a delegation and what Print says of a marked record.
func printed(c dns.Change) string {
	values := strings.Join(c.Held, ", ")
	in := " in " + c.Zone
	if c.Kind == dns.DelegateZone {
		in = ""
	}
	switch {
	case c.Kind == dns.MakeZone:
		return "make the zone " + c.Zone + " at " + c.Provider
	case c.Kind == dns.GrantZone:
		return "grant " + c.Writer + " the right to write " + c.Zone
	case c.HeldWithoutValues:
		return "delete the marker of " + c.Record.Name + " " + c.Record.Type + " at " + c.Provider + ". The record stays: it is an alias or the like, so delete it there if nothing uses it"
	case c.Kind == dns.DeleteRecord && values == "":
		return "delete the marker of " + c.Record.Name + " " + c.Record.Type + ", which is gone, from " + c.Zone + " at " + c.Provider
	case c.Kind == dns.DeleteRecord:
		return "delete " + c.Record.String() + values + " from " + c.Zone + " at " + c.Provider
	case c.Kind == dns.DelegateZone && len(c.Record.Values) == 0:
		return "delegate " + c.Zone + " at " + c.Provider + ", to the name servers it is made with"
	case values == "":
		return "write " + c.Record.String() + in
	case slices.Equal(c.Held, c.Record.Values):
		return "mark " + c.Record.String() + in
	}
	return "change " + c.Record.String() + in + ", from " + values
}

// wantEachPrintedChange requires the plan's changes to be those it prints, each once.
func wantEachPrintedChange(t *testing.T, plan dns.Plan, out string) {
	t.Helper()
	var got, want []string
	for _, c := range plan.Changes() {
		got = append(got, printable.Text(printed(c)))
	}
	for line := range strings.Lines(out) {
		if change, ok := strings.CutPrefix(strings.TrimSuffix(line, "\n"), "dns: would "); ok {
			change, _, _ = strings.Cut(change, " as the ")
			want = append(want, delegatedFrom.ReplaceAllString(change, "$1$2"))
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	wantLines(t, got, want...)
}

// changes are those of the world's plan as it is now.
func (w *world) changes(t *testing.T) []dns.Change {
	t.Helper()
	return w.plan(t).Changes()
}

// plan is the world's plan as it is now.
func (w *world) plan(t *testing.T) dns.Plan {
	t.Helper()
	env, err := tool.For(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	drivers, err := dns.OpenAll(context.Background(), env, w.dns, w.cluster)
	if err != nil {
		t.Fatal(err)
	}
	wanted, err := dns.Want(w.dns, w.cluster, address, func(p, c string) bool { return drivers[p].Has(c) })
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range drivers {
		d.Login(map[string]string{"token": dnstest.Credential})
	}
	plan, err := dns.NewPlan(context.Background(), wanted, drivers)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestChangesAreThoseOfThePlan(t *testing.T) {
	const api, infra, zone = "k8s.ci.infra.example.com", "infra.example.com", "ci.infra.example.com"
	both := []string{"203.0.113.1", "203.0.113.2"}
	servers := []string{"ns1.fake.test", "ns2.fake.test"}
	for name, tc := range map[string]struct {
		// made is whether the DNS is made before change.
		made   bool
		change func(t *testing.T, w *world)
		want   []dns.Change
	}{
		"everything to make": {false, func(_ *testing.T, w *world) {
			w.cluster.DNS.AppZones = []string{"dev.example.com"}
			w.cluster.DNS.Writers = map[string]string{"main": "writer-ci"}
		}, []dns.Change{
			{Kind: dns.MakeZone, Zone: zone, Provider: "main"},
			{Kind: dns.WriteRecord, Zone: zone, Provider: "main", Record: dns.Record{Name: api, Type: "A", Values: both}},
			{Kind: dns.DelegateZone, Zone: zone, Provider: "main", Record: dns.Record{Name: zone, Type: "NS"}},
			{Kind: dns.GrantZone, Zone: zone, Provider: "main", Writer: "writer-ci"},
			{Kind: dns.MakeZone, Zone: "dev.example.com", Provider: "main", App: true},
			{Kind: dns.DelegateZone, Zone: "dev.example.com", Provider: "main", App: true, Record: dns.Record{Name: "dev.example.com", Type: "NS"}},
			{Kind: dns.GrantZone, Zone: "dev.example.com", Provider: "main", Writer: "writer-ci", App: true},
		}},
		"a control plane gone from a host": {true, func(_ *testing.T, w *world) { w.cluster.Nodes = w.cluster.Nodes[1:] }, []dns.Change{
			{Kind: dns.ChangeAddresses, Zone: zone, Provider: "main", Record: dns.Record{Name: api, Type: "A", Values: both[1:]}, Held: both},
		}},
		"records without a marker": {true, func(t *testing.T, w *world) {
			s := w.fake.Read(t)
			s.Zones[zone].Records = nil
			s.Zones[infra].Records = nil
			w.fake.Write(t, s)
			w.fake.Put(t, zone, &adiv1.RecordSet{Name: api, Type: "A", Ttl: 60, Values: both})
			w.fake.Put(t, infra, &adiv1.RecordSet{Name: zone, Type: "NS", Ttl: 60, Values: servers})
		}, []dns.Change{
			{Kind: dns.WriteRecord, Zone: zone, Provider: "main", Record: dns.Record{Name: api, Type: "A", Values: both}, Held: both},
			{Kind: dns.DelegateZone, Zone: zone, Provider: "main", Record: dns.Record{Name: zone, Type: "NS", Values: servers}, Held: servers},
		}},
		"records no longer wanted, one of them gone": {true, func(t *testing.T, w *world) {
			for _, name := range []string{"old", "gone"} {
				w.fake.Put(t, zone, &adiv1.RecordSet{Name: "_autark8s-a-" + name + "." + zone, Type: "TXT", Ttl: 300, Values: []string{"heritage=autark8s,cluster=ci"}})
			}
			w.fake.Put(t, zone, &adiv1.RecordSet{Name: "old." + zone, Type: "A", Ttl: 300, Values: []string{"198.51.100.7"}})
		}, []dns.Change{
			{Kind: dns.DeleteRecord, Zone: zone, Provider: "main", Record: dns.Record{Name: "old." + zone, Type: "A"}, Held: []string{"198.51.100.7"}},
			{Kind: dns.DeleteRecord, Zone: zone, Provider: "main", Record: dns.Record{Name: "gone." + zone, Type: "A"}},
		}},
		"a record no longer wanted that is an alias": {true, func(t *testing.T, w *world) { w.putMarked(t, zone, "old."+zone) }, []dns.Change{
			{Kind: dns.DeleteRecord, Zone: zone, Provider: "main", Record: dns.Record{Name: "old." + zone, Type: "A"}, HeldWithoutValues: true},
		}},
		"nothing": {true, func(*testing.T, *world) {}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			dnstest.Capabilities(t, "fake", "zones", "writer-grants")
			if tc.made {
				w.mustSync(t, true)
			}
			tc.change(t, w)
			if got := w.changes(t); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got\n%+v\nwant\n%+v", got, tc.want)
			}
			w.mustSync(t, false)
		})
	}
}

func TestTheDomainsZoneIsNoAppZoneThoughTheClusterStatesIt(t *testing.T) {
	w := withoutTheDomainsZone(t, "main")
	dnstest.Capabilities(t, "fake", "zones")
	w.dns.Zones["infra.example.com"] = project.DNSZone{Provider: "main"}
	w.cluster.DNS.AppZones = []string{"infra.example.com"}
	for _, c := range w.changes(t) {
		if c.App {
			t.Errorf("an app zone: %+v", c)
		}
	}
}
