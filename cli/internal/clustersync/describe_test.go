// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/entail"
)

func TestFilesAreCounted(t *testing.T) {
	written, removed := entail.Change{Action: entail.Create}, entail.Change{Action: entail.Remove}
	for want, changes := range map[string][]entail.Change{
		"Files: 2 written":            {written, {Action: entail.Update}},
		"Files: 1 written, 2 removed": {removed, written, removed},
		"Files: 1 removed":            {removed},
	} {
		if got := filesTitle(changes); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestDNSNamesEachZoneRecordAndDelete(t *testing.T) {
	record := func(kind dns.ChangeKind, name string, held, values []string) dns.Change {
		return dns.Change{Kind: kind, Zone: "ci.example.net", Provider: "main", Record: dns.Record{Name: name, Type: "A", Values: values}, Held: held}
	}
	delegation := func(held ...string) dns.Change {
		return dns.Change{Kind: dns.DelegateZone, Zone: "shop.example.net", Provider: "main", Parent: "example.net", App: true,
			Record: dns.Record{Name: "shop.example.net", Type: "NS", Values: []string{"ns1"}}, Held: held}
	}
	app := dns.Change{Kind: dns.MakeZone, Zone: "shop.example.net", Provider: "main", App: true}
	grant := dns.Change{Kind: dns.GrantZone, Zone: "shop.example.net", Provider: "main", Writer: "w\x1b", App: true}
	for name, c := range map[string]struct {
		changes []dns.Change
		title   string
		lines   []string
	}{
		"an app zone alone":             {[]dns.Change{app, delegation()}, "DNS: app zone shop.example.net made and delegated", nil},
		"with its grant, made readable": {[]dns.Change{app, delegation(), grant}, "DNS: app zone shop.example.net made, delegated and granted to w?", nil},
		"another delegation":            {[]dns.Change{delegation("ns9")}, "DNS: app zone shop.example.net delegated to other name servers", nil},
		"a delegation that is marked":   {[]dns.Change{delegation("ns1")}, "DNS: app zone shop.example.net delegated", nil},
		"a delete alone":                {[]dns.Change{record(dns.DeleteRecord, "old", []string{"1.1.1.1"}, nil)}, "DNS", []string{"DELETE old A 1.1.1.1 from ci.example.net at main"}},
		"the API's record alone": {[]dns.Change{record(dns.ChangeAddresses, "k8s", []string{"1.1.1.1"}, []string{"2.2.2.2"})}, "DNS",
			[]string{"change k8s A to 2.2.2.2, from 1.1.1.1"}},
		"everything, the deletes last": {[]dns.Change{
			record(dns.DeleteRecord, "gone", nil, nil), record(dns.DeleteRecord, "old", []string{"1.1.1.1\x1b"}, nil),
			{Kind: dns.MakeZone, Zone: "ci.example.net", Provider: "main"}, record(dns.WriteRecord, "k8s", nil, []string{"2.2.2.2"}),
			record(dns.WriteRecord, "there", []string{"3.3.3.3"}, []string{"3.3.3.3"}), app, delegation(),
		}, "DNS", []string{
			"zone ci.example.net made", "app zone shop.example.net made and delegated", "write k8s A 2.2.2.2", "mark there A 3.3.3.3, which exists, as the cluster's",
			"delete the marker of gone A, which is gone, from ci.example.net at main", "DELETE old A 1.1.1.1? from ci.example.net at main",
		}},
	} {
		t.Run(name, func(t *testing.T) {
			title, lines := dnsTitle(c.changes)
			if title != c.title || !slices.Equal(lines, c.lines) {
				t.Errorf("got %q\n  %s\nwant %q\n  %s", title, strings.Join(lines, "\n  "), c.title, strings.Join(c.lines, "\n  "))
			}
		})
	}
}

func TestWhatIsHeldBackIsShownInItsOrderOnItsStreams(t *testing.T) {
	var h held
	var out, errOut, both bytes.Buffer
	o, e := h.streams(&out, &errOut)
	_, _ = o.Write([]byte("a"))
	_, _ = e.Write([]byte("b"))
	_, _ = o.Write([]byte("c"))
	if out.Len()+errOut.Len() > 0 {
		t.Error("it is shown at once")
	}
	h.show()
	if out.String() != "ac" || errOut.String() != "b" {
		t.Errorf("out %q, err %q", &out, &errOut)
	}
	o, e = h.streams(&both, &both)
	_, _ = o.Write([]byte("1"))
	_, _ = e.Write([]byte("2"))
	_, _ = o.Write([]byte("3"))
	h.show()
	if both.String() != "123" || o != e {
		t.Errorf("one place for both has %q", &both)
	}
}

func TestTwoFilesOfOnePlaceAreHeldAsOneStream(t *testing.T) {
	path := filepath.Join(t.TempDir(), "terminal")
	open := func() *os.File {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	var h held
	if out, errOut := h.streams(open(), open()); out != errOut {
		t.Error("they are two streams, so the lines of a tool can change their order")
	}
}
