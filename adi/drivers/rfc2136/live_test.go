// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package rfc2136

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
	"google.golang.org/protobuf/proto"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/adi/sdk/client"
	"github.com/a-h-i/autark8s/adi/sdk/conformance"
)

// TestLive runs the conformance test on a real server, and compares its refusals with the fake's. It runs only with
// ADI_RFC2136_LIVE=1, on the server the environment names, which has the keys and the zones that live-bind makes. A
// zone with "signed" in its name is one the server signs.
func TestLive(t *testing.T) {
	if os.Getenv("ADI_RFC2136_LIVE") != "1" {
		t.Skip("ADI_RFC2136_LIVE is not 1")
	}
	variable := func(name string) string {
		value := os.Getenv(name)
		if value == "" {
			t.Fatalf("%s is not set", name)
		}
		return value
	}
	server := account(t, variable("ADI_RFC2136_SERVER"), variable("ADI_RFC2136_PORT"), keyName, variable("ADI_RFC2136_TSIG_SECRET"))
	for zone := range strings.FieldsSeq(variable("ADI_RFC2136_ZONES")) {
		t.Run(zone, func(t *testing.T) {
			if strings.Contains(zone, "signed") {
				waitForSignatures(t, server, zone)
			}
			live(t, server, zone)
		})
	}
}

// TestLiveOnTheFake keeps the live test itself working.
func TestLiveOnTheFake(t *testing.T) { live(t, serve(t, zone).account(t), zone) }

func live(t *testing.T, account *adiv1.Provider, zone string) {
	t.Run("refusals", func(t *testing.T) {
		fake, real := refusals(t, serve(t, zone).account(t), zone), refusals(t, account, zone)
		for name, want := range fake {
			if real[name] != want {
				t.Errorf("%s: the server's answer is taken as %q, and the fake's as %q", name, real[name], want)
			}
		}
	})
	t.Run("algorithms", func(t *testing.T) {
		for algorithm, name := range keys {
			signed := proto.CloneOf(account)
			signed.Credentials["tsig_algorithm"], signed.Credentials["tsig_key_name"] = algorithm, name
			if _, err := list(t, signed, zone); err != nil {
				t.Errorf("%s: %v", algorithm, err)
			}
		}
	})
	t.Run("a signed delegation", func(t *testing.T) { delegation(t, account, zone) })
	t.Run("the names of ownership records", func(t *testing.T) { ownershipNames(t, client.InProcess(Driver("live")), account, zone) })
	t.Run("conformance", func(t *testing.T) {
		conformance.Run(t, conformance.Setup{Driver: client.InProcess(Driver("live")), Provider: account, Zone: zone})
	})
}

// delegation makes a child zone's NS and DS sets, and one of a type with data in hexadecimal, in the spelling a server
// does not use, then takes them away. Each batch is sent twice.
func delegation(t *testing.T, account *adiv1.Provider, zone string) {
	set := func(label, kind, value string) *adiv1.RecordSet {
		return &adiv1.RecordSet{Name: label + "." + zone, Type: kind, Ttl: 60, Values: []string{value}}
	}
	sets := []*adiv1.RecordSet{
		set("adi-child", "DS", "12345 13 2 "+strings.Repeat("ab", 32)),
		set("adi-child", "NS", "ns.example.net"),
		set("adi-hash", "TLSA", "3 1 1 "+strings.Repeat("AB", 32)),
	}
	for _, change := range []func(*adiv1.RecordSet) *adiv1.Change{create, remove} {
		for range 2 {
			if err := apply(t, account, zone, change(sets[0]), change(sets[1]), change(sets[2])); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// refusals gives the code of each error the driver counts on a server to cause.
func refusals(t *testing.T, account *adiv1.Provider, zone string) map[string]sdk.Code {
	t.Helper()
	with := func(credentials map[string]string) *adiv1.Provider {
		other := proto.CloneOf(account)
		maps.Copy(other.Credentials, credentials)
		return other
	}
	codes := map[string]sdk.Code{}
	answered := func(name string, err error) {
		t.Helper()
		if err == nil {
			codes[name] = ""
			return
		}
		t.Logf("%s: %v", name, err)
		codes[name] = sdk.AsError(err).Code
	}
	address := &adiv1.RecordSet{Name: "adi-refusals." + zone, Type: "A", Ttl: 60, Values: []string{"192.0.2.1"}}
	alias := &adiv1.RecordSet{Name: address.GetName(), Type: "CNAME", Ttl: 60, Values: []string{"target.example.net"}}

	_, err := list(t, with(map[string]string{"tsig_secret": encoded("another secret")}), zone)
	answered("a key with another secret", err)
	_, err = list(t, with(map[string]string{"tsig_key_name": "unknown"}), zone)
	answered("a key it doesn't know", err)
	_, err = list(t, with(map[string]string{"tsig_key_name": stranger}), zone)
	answered("a key with no rights", err)
	_, err = list(t, account, "adi-missing.invalid")
	answered("a zone it doesn't serve", err)

	if err := apply(t, account, zone, create(address)); err != nil {
		t.Fatal(err)
	}
	answered("a CNAME beside an A", apply(t, account, zone, create(alias)))
	other := proto.CloneOf(address)
	other.Values = []string{"192.0.2.2"}
	answered("a create of a set made since it was read", sendStale(t, account, zone, contents{}, create(other)))
	was, err := toDNS(other)
	if err != nil {
		t.Fatal(err)
	}
	stale := contents{keyOf(was[0]): was}
	answered("an update of a set changed since it was read", sendStale(t, account, zone, stale, update(other, address)))
	answered("a delete of a set changed since it was read", sendStale(t, account, zone, stale, remove(other)))
	if held, err := list(t, account, zone); err != nil || !slices.ContainsFunc(held, func(set *adiv1.RecordSet) bool { return proto.Equal(set, address) }) {
		t.Errorf("the zone holds %v, %v, want %v still in it", held, err, address)
	}
	if err := apply(t, account, zone, remove(address)); err != nil {
		t.Fatal(err)
	}
	return codes
}

// sendStale sends the update for a change that was worked out on what the zone held before.
func sendStale(t *testing.T, account *adiv1.Provider, zone string, held contents, change *adiv1.Change) error {
	t.Helper()
	opened, err := open(t.Context(), account.GetSettings().AsMap(), account.GetCredentials())
	if err != nil {
		t.Fatal(err)
	}
	w, err := plan(held, change)
	if err != nil {
		t.Fatal(err)
	}
	return opened.(*provider).send(t.Context(), zone, []write{w})
}

// waitForSignatures ends once the server has signed a zone.
func waitForSignatures(t *testing.T, account *adiv1.Provider, zone string) {
	t.Helper()
	opened, err := open(t.Context(), account.GetSettings().AsMap(), account.GetCredentials())
	if err != nil {
		t.Fatal(err)
	}
	for range 60 {
		held, err := opened.(*provider).transfer(t.Context(), zone)
		if err != nil {
			t.Fatal(err)
		}
		if len(held[setKey{zone + ".", dns.TypeRRSIG}]) > 0 {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("the server has not signed %s", zone)
}
