// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func TestResolveGivesTheServerNumberAHostFileRecords(t *testing.T) {
	const (
		invalid = "atlas: provider_id must be a positive decimal server number"
		tagged  = "topology/hosts/atlas.yaml: line 4: a value has a tag such as !!binary: write it as plain text"
	)
	for _, tc := range []struct {
		name, region, id string
		want             int
		refusal          string
	}{
		{"none", "fsn1.hetzner", "", 0, ""},
		{"a number", "fsn1.hetzner", "provider_id: 101", 101, ""},
		{"quoted", "fsn1.hetzner", `provider_id: "101"`, 101, ""},
		{"leading zero", "fsn1.hetzner", `provider_id: "0101"`, 101, ""},
		{"leading zero, not quoted", "fsn1.hetzner", "provider_id: 0101", 101, ""},
		{"empty", "fsn1.hetzner", `provider_id: ""`, 0, invalid},
		{"zero", "fsn1.hetzner", "provider_id: 0", 0, invalid},
		{"negative", "fsn1.hetzner", "provider_id: -1", 0, invalid},
		{"signed", "fsn1.hetzner", `provider_id: "+101"`, 0, invalid},
		{"text", "fsn1.hetzner", "provider_id: server", 0, invalid},
		{"explicit string", "fsn1.hetzner", "provider_id: !!str 101", 101, ""},
		{"not an octal, read as a float", "fsn1.hetzner", "provider_id: 0109", 0, invalid},
		{"explicit float", "fsn1.hetzner", "provider_id: !!float 101", 0, invalid},
		{"binary", "fsn1.hetzner", "provider_id: !!binary MTAx", 0, tagged},
		{"custom tag", "fsn1.hetzner", "provider_id: !custom 101", 0, tagged},
		{"another provider's text", "home.lan", "provider_id: server", 0, ""},
	} {
		h, err := resolve("atlas", []byte("name: atlas\nregion: "+tc.region+"\naddress: 198.51.100.10\n"+tc.id+"\n"))
		if tc.refusal != "" {
			if err == nil || err.Error() != tc.refusal {
				t.Errorf("%s: got %v, want %s", tc.name, err, tc.refusal)
			}
			continue
		}
		if want := (identity{"atlas", "198.51.100.10", tc.region, tc.want}); err != nil || h != want {
			t.Errorf("%s: got %+v, %v, want %+v", tc.name, h, err, want)
		}
	}
}

func TestIdentitiesNamesABrokenFileOnPrintableLines(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(topology.HostsDir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(topology.HostFile(root, "at\x1b[2Jlas"), []byte("name: atlas\nregion: fsn1.hetzner\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := identities(root)
	if want := `"at\x1b[2Jlas" is not a host's name: lower-case letters, digits and dashes, starting with a letter`; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

const (
	addressA = "198.51.100.10"
	addressB = "198.51.100.11"
	disagree = "atlas: provider_id and Robot address disagree: "
)

func TestMatchWantsTheNumberAndTheAddressToAgree(t *testing.T) {
	a, b := server{Number: 101, IP: addressA}, server{Number: 202, IP: addressB}
	bare := server{Number: 101}
	for _, tc := range []struct {
		name    string
		host    identity
		servers []server
		want    int
		refusal string
	}{
		{"address alone", identity{Address: addressA}, []server{a, b}, 101, ""},
		{"number and address", identity{Address: addressA, Number: 101}, []server{a, b}, 101, ""},
		{"neither", identity{Address: "192.0.2.1", Number: 999}, []server{a, b}, 0, ""},
		{"another server's number", identity{Address: addressA, Number: 202}, []server{a, b}, 0, disagree + "202 at 198.51.100.10 does not match Robot server 101 at 198.51.100.10"},
		{"a number Robot lacks", identity{Address: addressA, Number: 999}, []server{a, b}, 0, disagree + "999 at 198.51.100.10 does not match Robot server 101 at 198.51.100.10"},
		{"an address Robot lacks", identity{Address: "192.0.2.1", Number: 101}, []server{a, b}, 0, disagree + "101 at 192.0.2.1 does not match Robot server 101 at 198.51.100.10"},
		{"another provider's number", identity{Address: "192.0.2.1", Region: "home.lan", Number: 101}, []server{a, b}, 0, ""},
		{"another region's number and address", identity{Address: addressA, Region: "home.lan", Number: 101}, []server{a, b}, 101, ""},
		{"another region's number at a server's address", identity{Address: addressA, Region: "home.lan", Number: 202}, []server{a, b}, 0, disagree + "202 at 198.51.100.10 does not match Robot server 101 at 198.51.100.10"},
		{"no IPv4 at Robot", identity{Address: addressA, Number: 101}, []server{bare, b}, 101, "Robot server 101 for atlas has no IPv4 address"},
		{"no IPv4 at Robot, address held by another", identity{Address: addressB, Number: 101}, []server{bare, b}, 0, disagree + "101 at 198.51.100.11 does not match Robot server 202 at 198.51.100.11. Robot server 101 for atlas has no IPv4 address"},
		{"no IPv4 at Robot, no number", identity{Address: addressA}, []server{bare, b}, 0, ""},
		{"address listed twice", identity{Address: addressA}, []server{a, {Number: 303, IP: addressA}}, 0, "atlas: ambiguous address 198.51.100.10"},
		{"number listed twice", identity{Address: addressA}, []server{a, {Number: 101, IP: addressB}}, 0, "atlas: duplicate Robot server number 101"},
	} {
		tc.host.Name = "atlas"
		if tc.host.Region == "" {
			tc.host.Region = "fsn1.hetzner"
		}
		reversed := slices.Clone(tc.servers)
		slices.Reverse(reversed)
		for order, servers := range map[string][]server{"in order": tc.servers, "reversed": reversed} {
			s, err := tc.host.match(servers)
			got := ""
			if err != nil {
				got = err.Error()
			}
			if s.Number != tc.want || got != tc.refusal {
				t.Errorf("%s, %s: got server %d, %q, want %d, %q", tc.name, order, s.Number, got, tc.want, tc.refusal)
			}
		}
	}
}

func TestRescueTargetSaysWhyNoServerIsAtAHostsAddress(t *testing.T) {
	const none = "no Robot server matches the address"
	moved := identity{"atlas", "192.0.2.44", "fsn1.hetzner", 101}
	for _, tc := range []struct {
		name, target, want string
		server             server
	}{
		{"by name", "atlas", none + ": " + disagree + "101 at 192.0.2.44 does not match Robot server 101 at 198.51.100.10", server{Number: 101, IP: addressA}},
		{"by address", "192.0.2.44", none + ": " + disagree + "101 at 192.0.2.44 does not match Robot server 101 at 198.51.100.10", server{Number: 101, IP: addressA}},
		{"no IPv4 at Robot", "atlas", none + ": Robot server 101 for atlas has no IPv4 address", server{Number: 101}},
		{"unknown number", "atlas", none, server{Number: 202, IP: addressB}},
		{"no host there", "192.0.2.45", none, server{Number: 101, IP: addressA}},
	} {
		if _, _, err := rescueTarget([]identity{moved}, []server{tc.server}, tc.target); err == nil || err.Error() != tc.want {
			t.Errorf("%s: got %v, want %s", tc.name, err, tc.want)
		}
	}
}

func TestRescueTargetGivesEveryReasonAHostDisagrees(t *testing.T) {
	host := identity{"atlas", addressA, "fsn1.hetzner", 202}
	held, bare := server{Number: 101, IP: addressA}, server{Number: 202}
	want := disagree + "202 at 198.51.100.10 does not match Robot server 101 at 198.51.100.10. Robot server 202 for atlas has no IPv4 address"
	for _, servers := range [][]server{{held, bare}, {bare, held}} {
		for _, target := range []string{"atlas", addressA} {
			if _, _, err := rescueTarget([]identity{host}, servers, target); err == nil || err.Error() != want {
				t.Errorf("%s, server %d first: got %v, want %s", target, servers[0].Number, err, want)
			}
		}
	}
}

func TestCompareMarksABrokenHostAndGoesOn(t *testing.T) {
	no := false
	at := func(number int, ip string) server { return server{Number: number, IP: ip, Cancelled: &no} }
	servers := []server{at(101, addressA), at(202, addressB), at(303, "")}
	host := func(name, address string, number int) hostFile {
		return hostFile{name: name, identity: identity{name, address, "fsn1.hetzner", number}}
	}
	files := []hostFile{
		{name: "bad", err: errors.New("bad file")},
		host("gone", "192.0.2.1", 0),
		host("good", addressA, 101),
		{name: "local", identity: identity{"local", "192.0.2.2", "home.lan", 0}},
		host("no-ipv4", "192.0.2.3", 303),
		host("second", addressA, 0),
		host("stale", addressB, 999),
	}
	rows, problems := compare(files, servers)
	want := []listRow{
		{"known", "good", addressA, servers[0]},
		{"new", "", addressB, servers[1]},
		{"known", "no-ipv4", "", servers[2]},
		{"broken", "bad", "", server{}},
		{"gone", "gone", "192.0.2.1", server{}},
		{"broken", "second", addressA, server{}},
		{"broken", "stale", addressB, server{}},
	}
	if len(rows) != len(want) {
		t.Fatalf("got %+v", rows)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("row %d: got %+v, want %+v", i, rows[i], want[i])
		}
	}
	wantProblems := "bad file\n" +
		"multiple project hosts claim Robot server 101: good and second\n" +
		"stale: provider_id and Robot address disagree: 999 at 198.51.100.11 does not match Robot server 202 at 198.51.100.11"
	if got := errors.Join(problems...); got == nil || strings.TrimSpace(got.Error()) != wantProblems {
		t.Errorf("got %v, want %s", got, wantProblems)
	}
}
