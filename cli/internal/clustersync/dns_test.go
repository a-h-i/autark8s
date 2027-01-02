// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/dns"
)

func TestDNSNamesEachZoneRecordAndDelete(t *testing.T) {
	record := func(kind dns.ChangeKind, name string, held, values []string) dns.Change {
		return dns.Change{Kind: kind, Zone: "ci.example.net", Provider: "main", Record: dns.Record{Name: name, Type: "A", Values: values}, Held: held}
	}
	delegation := func(held ...string) dns.Change {
		return dns.Change{Kind: dns.DelegateZone, Zone: "shop.example.net", Provider: "main", App: true,
			Record: dns.Record{Name: "shop.example.net", Type: "NS", Values: []string{"ns1"}}, Held: held}
	}
	emptyTXT := record(dns.DeleteRecord, "old", []string{""}, nil)
	emptyTXT.Record.Type = "TXT"
	app := dns.Change{Kind: dns.MakeZone, Zone: "shop.example.net", Provider: "main", App: true}
	grant := dns.Change{Kind: dns.GrantZone, Zone: "shop.example.net", Provider: "main", Writer: "w\x1b", App: true}
	for name, c := range map[string]struct {
		changes []dns.Change
		title   string
		lines   []string
		deletes []string
	}{
		"an app zone alone":             {[]dns.Change{app, delegation()}, "DNS: app zone shop.example.net made and delegated", nil, nil},
		"with its grant, made readable": {[]dns.Change{app, delegation(), grant}, "DNS: app zone shop.example.net made, delegated and granted to w?", nil, nil},
		"another delegation":            {[]dns.Change{delegation("ns9")}, "DNS: app zone shop.example.net delegated to other name servers", nil, nil},
		"a delegation that is marked":   {[]dns.Change{delegation("ns1")}, "DNS: app zone shop.example.net delegated", nil, nil},
		"a delete alone":                {[]dns.Change{record(dns.DeleteRecord, "old", []string{"1.1.1.1"}, nil)}, "", nil, []string{"DNS: DELETE old A 1.1.1.1 from ci.example.net at main"}},
		"an empty TXT value":            {[]dns.Change{emptyTXT}, "", nil, []string{`DNS: DELETE old TXT "" from ci.example.net at main`}},
		"the API's record alone": {[]dns.Change{record(dns.ChangeAddresses, "k8s", []string{"1.1.1.1"}, []string{"2.2.2.2"})}, "DNS",
			[]string{"change k8s A to 2.2.2.2, from 1.1.1.1"}, nil},
		"everything, the deletes last": {[]dns.Change{
			record(dns.DeleteRecord, "gone", nil, nil), record(dns.DeleteRecord, "old", []string{"1.1.1.1\x1b"}, nil),
			{Kind: dns.MakeZone, Zone: "ci.example.net", Provider: "main"}, record(dns.WriteRecord, "k8s", nil, []string{"2.2.2.2"}),
			record(dns.WriteRecord, "there", []string{"3.3.3.3"}, []string{"3.3.3.3"}), app, delegation(),
		}, "DNS", []string{
			"zone ci.example.net made", "app zone shop.example.net made and delegated", "write k8s A 2.2.2.2", "mark there A 3.3.3.3, which exists, as the cluster's",
		}, []string{"DNS: delete the marker of gone A, which is gone, from ci.example.net at main", "DNS: DELETE old A 1.1.1.1? from ci.example.net at main"}},
	} {
		t.Run(name, func(t *testing.T) {
			var actions []dns.Action
			for _, change := range c.changes {
				actions = append(actions, dns.Action{Change: change})
			}
			writes, deletes := dnsChanges(actions, nil, nil)
			var title string
			var lines, titles []string
			if len(writes.Steps) == 1 {
				title, lines = writes.Steps[0].Title, writes.Steps[0].Lines
			} else if len(writes.Steps) != 0 || c.title != "" {
				t.Fatalf("unexpected writes: %v", writes.Steps)
			}
			for _, step := range deletes.Steps {
				titles = append(titles, step.Title)
			}
			if !slices.Equal(titles, c.deletes) {
				t.Errorf("deletes %q, want %q", titles, c.deletes)
			}
			if title != c.title || !slices.Equal(lines, c.lines) {
				t.Errorf("got %q\n  %s\nwant %q\n  %s", title, strings.Join(lines, "\n  "), c.title, strings.Join(c.lines, "\n  "))
			}
		})
	}
}
