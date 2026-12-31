// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package route53

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/adi/sdk/client"
	"github.com/a-h-i/autark8s/adi/sdk/conformance"
)

const (
	zone      = "example.com"
	principal = "arn:aws:iam::" + accountID + ":user/dns/writer"
	foreign   = "arn:aws:iam::" + accountID + ":user/foreign"
	secret    = "sentinel-secret-key"
)

func account() *adiv1.Provider {
	return &adiv1.Provider{Settings: &structpb.Struct{Fields: map[string]*structpb.Value{}},
		Credentials: map[string]string{"access_key_id": "AKIASENTINEL", "secret_access_key": secret}}
}

func connect(c *cloud) adiv1.DriverClient { return adiv1.NewDriverClient(client.InProcess(c.driver())) }

func apply(t *testing.T, c *cloud, changes ...*adiv1.Change) error {
	t.Helper()
	_, err := connect(c).RecordsApply(t.Context(), &adiv1.RecordsApplyRequest{Provider: account(), Zone: zone, Changes: changes})
	return err
}

func list(t *testing.T, c *cloud) ([]*adiv1.RecordSet, error) {
	t.Helper()
	listed, err := connect(c).RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: account(), Zone: zone})
	return listed.GetRecords(), err
}

func address(name, value string) *adiv1.RecordSet {
	return &adiv1.RecordSet{Name: name + "." + zone, Type: "A", Ttl: 60, Values: []string{value}}
}

func create(set *adiv1.RecordSet) *adiv1.Change {
	return &adiv1.Change{Change: &adiv1.Change_Create{Create: set}}
}

func update(from, to *adiv1.RecordSet) *adiv1.Change {
	return &adiv1.Change{Change: &adiv1.Change_Update_{Update: &adiv1.Change_Update{From: from, To: to}}}
}

func remove(set *adiv1.RecordSet) *adiv1.Change {
	return &adiv1.Change{Change: &adiv1.Change_Delete{Delete: set}}
}

func wantError(t *testing.T, err error, code sdk.Code, retryable bool, text string) {
	t.Helper()
	var failure *sdk.Error
	if !errors.As(err, &failure) || failure.Code != code || failure.Retryable != retryable || !strings.Contains(failure.Message, text) {
		t.Errorf("got %#v, want the code %s, retryable %t, and %q in the message", err, code, retryable, text)
	}
}

func TestConformance(t *testing.T) {
	c := newCloud("aaa.example.com", zone, "example.net")
	c.page = 3
	for _, user := range []string{principal, foreign, "arn:aws:iam::" + accountID + ":user/a", "arn:aws:iam::" + accountID + ":user/z"} {
		c.addUser(user)
	}
	c.users[foreign]["by-hand"] = policyDocument("aws", hostedZone{id: c.zone(zone).id})
	conformance.Run(t, conformance.Setup{
		Driver: client.InProcess(c.driver()), Provider: account(),
		Zone: zone, NewZone: "new." + zone, Principal: principal,
		ForeignPrincipal: foreign,
		ForeignHeld:      func() bool { return len(c.users[foreign]) == 1 && c.users[foreign]["by-hand"] != "" },
	})
}

func TestZonesAreFoundByNameAmongThePublicOnes(t *testing.T) {
	c := newCloud()
	c.addZone(zone).private = true
	_, err := list(t, c)
	wantError(t, err, sdk.NotFound, false, "no public hosted zone example.com")

	first := c.addZone(zone)
	if _, err := list(t, c); err != nil {
		t.Errorf("beside a private zone of the name: %v", err)
	}
	second := c.addZone(zone)
	c.page = 1
	for name, call := range map[string]func() error{
		"records-list": func() error { _, err := list(t, c); return err },
		"zone-delete": func() error {
			_, err := connect(c).ZoneDelete(t.Context(), &adiv1.ZoneDeleteRequest{Provider: account(), Zone: zone})
			return err
		},
		"zone-ensure": func() error {
			_, err := connect(c).ZoneEnsure(t.Context(), &adiv1.ZoneEnsureRequest{Provider: account(), Zone: zone})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) { wantError(t, call(), sdk.Conflict, false, first.id+" and "+second.id) })
	}
	if len(c.zones) != 3 {
		t.Errorf("the account has %d zones, want the 3 it had", len(c.zones))
	}
}

// Two calls at once find no zone, and Route 53 would make both.
func TestZoneEnsureAtOnceMakesOneZone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newCloud()
		ensure := func() (*adiv1.ZoneEnsureResponse, error) {
			return connect(c).ZoneEnsure(t.Context(), &adiv1.ZoneEnsureRequest{Provider: account(), Zone: zone})
		}
		time.Sleep(30 * time.Second)
		c.beforeChange = func() {
			c.references[reference(zone, time.Now().Add(-20*time.Second))] = true
			c.addZone(zone)
		}
		got, err := ensure()
		if err != nil || got.GetCreated() || len(got.GetZone().GetNameServers()) != 4 || len(c.zones) != 1 || c.made != 1 {
			t.Errorf("got %v, %v with %d zones of %d made, want the other call's zone alone", got, err, len(c.zones), c.made)
		}
		// A zone deleted within the minute can be made again once it has passed.
		c.zones = nil
		_, err = ensure()
		wantError(t, err, sdk.Unavailable, true, "within the last minute")
		time.Sleep(time.Minute)
		if got, err := ensure(); err != nil || !got.GetCreated() {
			t.Errorf("a minute later: got %v, %v, want a new zone", got, err)
		}
	})
}

// Each call takes the reference of its own minute, so Route 53 makes both zones.
func TestZoneEnsureAcrossAMinuteMakesOneZone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for apart := range 40 {
			c, created := newCloud(), make(chan bool, 2)
			c.latency = 100 * time.Millisecond
			ensure := func() {
				got, err := connect(c).ZoneEnsure(t.Context(), &adiv1.ZoneEnsureRequest{Provider: account(), Zone: zone})
				if err != nil || len(got.GetZone().GetNameServers()) != 4 {
					t.Errorf("%d0 ms apart: got %v, %v", apart, got, err)
				}
				created <- got.GetCreated()
			}
			time.Sleep(time.Until(time.Now().Truncate(time.Minute).Add(2*time.Minute - 105*time.Millisecond)))
			go ensure()
			time.Sleep(time.Duration(apart) * 10 * time.Millisecond)
			go ensure()
			if first, second := <-created, <-created; first == second || len(c.zones) != 1 {
				t.Errorf("%d0 ms apart: %d zones, and the calls say created %t and %t, want one of each", apart, len(c.zones), first, second)
			}
		}
	})
}

func TestZoneEnsureYieldsToAZoneThatStays(t *testing.T) {
	for name, tc := range map[string]struct {
		other   func() string
		waits   bool
		goes    bool
		created bool
	}{
		"an earlier call's": {other: func() string { return reference(zone, time.Now().Add(-time.Minute)) }},
		// Its caller's clock is ahead, or this call's request was slow.
		"a later call's, which has returned":   {other: func() string { return reference(zone, time.Now().Add(time.Minute)) }, waits: true},
		"a later call's, which yields":         {other: func() string { return reference(zone, time.Now().Add(time.Minute)) }, waits: true, goes: true, created: true},
		"another tool's":                       {other: func() string { return "zzz" }},
		"another tool's with a like reference": {other: func() string { return reference(zone, time.Now().Add(time.Minute)) + "-copy" }},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newCloud()
				var other *fakeZone
				c.beforeChange = func() {
					other = c.addZone(zone)
					other.reference = tc.other()
					if tc.goes {
						time.AfterFunc(1500*time.Millisecond, func() {
							c.mu.Lock()
							defer c.mu.Unlock()
							c.zones = slices.DeleteFunc(c.zones, func(z *fakeZone) bool { return z == other })
						})
					}
				}
				start := time.Now()
				got, err := connect(c).ZoneEnsure(t.Context(), &adiv1.ZoneEnsureRequest{Provider: account(), Zone: zone})
				if waited := time.Since(start) > 0; waited != tc.waits {
					t.Errorf("it took %s, want a wait: %t", time.Since(start), tc.waits)
				}
				if err != nil || got.GetCreated() != tc.created || len(c.zones) != 1 || (c.zones[0] == other) == tc.created {
					t.Errorf("got %v, %v with %d zones, want created %t and one zone", got, err, len(c.zones), tc.created)
				}
			})
		})
	}
}

// A zone that another caller has already written to is not this call's to delete.
func TestZoneEnsureDeletesNoZoneInUse(t *testing.T) {
	c := newCloud()
	c.beforeChange = func() {
		c.addZone(zone)
		c.beforeDelete = func() {
			c.zones[1].put(xmlSet{Name: "a.example.com.", Type: "A", TTL: seconds(60), Values: []string{"192.0.2.1"}})
		}
	}
	_, err := connect(c).ZoneEnsure(t.Context(), &adiv1.ZoneEnsureRequest{Provider: account(), Zone: zone})
	wantError(t, err, sdk.Conflict, false, "HostedZoneNotEmpty")
	if len(c.zones) != 2 {
		t.Errorf("the account has %d zones, want both", len(c.zones))
	}
}

func TestZoneDeleteEmptiesALargeZone(t *testing.T) {
	c := newCloud(zone)
	held := c.zone(zone)
	held.put(xmlSet{Name: "cdn.example.com.", Type: "A", AliasTarget: &xmlAlias{HostedZoneId: "Z2", DNSName: "x.cloudfront.net."}})
	held.put(xmlSet{Name: "split.example.com.", Type: "A", SetIdentifier: "a", Weight: seconds(1), TTL: seconds(60), Values: []string{"192.0.2.1"}})
	held.put(xmlSet{Name: "split.example.com.", Type: "A", SetIdentifier: "b", Weight: seconds(1), TTL: seconds(60), Values: []string{"192.0.2.2"}})
	held.put(xmlSet{Name: "child.example.com.", Type: "NS", TTL: seconds(60), Values: []string{"ns.example.net."}})
	for i := range 40 {
		held.put(xmlSet{Name: fmt.Sprintf("long-%d.example.com.", i), Type: "TXT", TTL: seconds(60), Values: []string{quote(strings.Repeat("x", 2000))}})
	}
	for i := range 1100 {
		held.put(xmlSet{Name: fmt.Sprintf("many-%d.example.com.", i), Type: "A", TTL: seconds(60), Values: []string{"192.0.2.1"}})
	}
	if _, err := connect(c).ZoneDelete(t.Context(), &adiv1.ZoneDeleteRequest{Provider: account(), Zone: zone}); err != nil || len(c.zones) != 0 {
		t.Errorf("got %v with %d zones left, want none", err, len(c.zones))
	}
}

func TestAnUpdateReplacesTheSetAsItIsWhateverTheTTLTheCallerSaw(t *testing.T) {
	c := newCloud(zone)
	c.zone(zone).put(xmlSet{Name: "a.example.com.", Type: "A", TTL: seconds(7), Values: []string{"192.0.2.2", "192.0.2.1"}})
	from := &adiv1.RecordSet{Name: "a." + zone, Type: "A", Ttl: 60, Values: []string{"192.0.2.1", "192.0.2.2"}}
	if err := apply(t, c, update(from, address("a", "192.0.2.3"))); err != nil {
		t.Fatal(err)
	}
	if got := c.zone(zone).get("a."+zone, "A"); !slices.Equal(got.Values, []string{"192.0.2.3"}) || *got.TTL != 60 {
		t.Errorf("the zone holds %v, want the new set", got)
	}
}

func TestASetThatChangesDuringTheCallIsNotOverwritten(t *testing.T) {
	old, wanted := address("a", "192.0.2.1"), address("a", "192.0.2.2")
	address := xmlSet{Name: "a.example.com.", Type: "A", TTL: seconds(60), Values: []string{"192.0.2.9"}}
	ttl := xmlSet{Name: "a.example.com.", Type: "A", TTL: seconds(7), Values: []string{"192.0.2.1"}}
	for name, tc := range map[string]struct {
		existing []*adiv1.Change
		change   *adiv1.Change
		theirs   xmlSet
	}{
		"create":            {nil, create(wanted), address},
		"update":            {[]*adiv1.Change{create(old)}, update(old, wanted), address},
		"delete":            {[]*adiv1.Change{create(old)}, remove(old), address},
		"update, a new TTL": {[]*adiv1.Change{create(old)}, update(old, wanted), ttl},
		"delete, a new TTL": {[]*adiv1.Change{create(old)}, remove(old), ttl},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCloud(zone)
			if err := apply(t, c, tc.existing...); err != nil {
				t.Fatal(err)
			}
			c.beforeChange = func() { c.zone(zone).put(tc.theirs) }
			wantError(t, apply(t, c, tc.change), sdk.Conflict, true, "changed during the call")
			if got := c.zone(zone).get("a."+zone, "A"); got == nil || !sameSet(*got, tc.theirs) {
				t.Errorf("the zone holds %v, want the other writer's set", got)
			}
		})
	}
}

// Route 53 deletes a set only in the spelling it holds.
func TestATextSpeltByAnotherToolIsReplacedAndDeleted(t *testing.T) {
	set := func(text string) *adiv1.RecordSet {
		return &adiv1.RecordSet{Name: "a." + zone, Type: "TXT", Ttl: 60, Values: []string{text}}
	}
	for name, change := range map[string]*adiv1.Change{"update": update(set("two parts"), set("new")), "delete": remove(set("two parts"))} {
		t.Run(name, func(t *testing.T) {
			c := newCloud(zone)
			c.zone(zone).put(xmlSet{Name: "a.example.com.", Type: "TXT", TTL: seconds(60), Values: []string{`"two" "\040parts"`}})
			if err := apply(t, c, change); err != nil {
				t.Fatal(err)
			}
			if got := c.zone(zone).get("a."+zone, "TXT"); (got != nil) != (name == "update") || got != nil && got.Values[0] != `"new"` {
				t.Errorf("the zone holds %v", got)
			}
		})
	}
}

func TestABatchWhoseAnswerIsLostSucceeds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newCloud(zone)
		c.loseAnswers = 1
		if err := apply(t, c, create(address("a", "192.0.2.1"))); err != nil || c.calls["ChangeResourceRecordSets"] != 2 {
			t.Errorf("got %v after %d batches, want success after 2", err, c.calls["ChangeResourceRecordSets"])
		}
	})
}

func TestARefusedBatchSaysWhy(t *testing.T) {
	c := newCloud(zone)
	if err := apply(t, c, create(address("a", "192.0.2.1"))); err != nil {
		t.Fatal(err)
	}
	alias := &adiv1.RecordSet{Name: "a." + zone, Type: "CNAME", Values: []string{"target.example.net"}}
	wantError(t, apply(t, c, create(alias)), sdk.Conflict, false, "same DNS name")
	if err := apply(t, c, remove(address("a", "192.0.2.1")), create(&adiv1.RecordSet{Name: "b." + zone, Type: "CNAME", Values: []string{"target.example.net"}})); err != nil {
		t.Fatal(err)
	}
	wantError(t, apply(t, c, create(address("b", "192.0.2.1"))), sdk.Conflict, false, "same DNS name")
	long := &adiv1.RecordSet{Name: "long." + zone, Type: "TXT", Values: []string{strings.Repeat("x", 4001)}}
	wantError(t, apply(t, c, create(long)), sdk.InvalidArgument, false, "maxLength '4000'")
}

func TestABatchOverRoute53sLimitsIsRefusedWhole(t *testing.T) {
	var long, many []*adiv1.Change
	for i := range 10 {
		long = append(long, create(&adiv1.RecordSet{Name: fmt.Sprintf("t%d.%s", i, zone), Type: "TXT", Values: []string{strings.Repeat("x", 3900)}}))
		set := &adiv1.RecordSet{Name: fmt.Sprintf("a%d.%s", i, zone), Type: "A"}
		for j := range 101 {
			set.Values = append(set.Values, fmt.Sprintf("192.0.2.%d", j))
		}
		many = append(many, create(set))
	}
	for name, changes := range map[string][]*adiv1.Change{"characters": long, "records": many} {
		t.Run(name, func(t *testing.T) {
			c := newCloud(zone)
			wantError(t, apply(t, c, changes...), sdk.InvalidArgument, false, "send fewer changes at a time")
			if c.calls["ChangeResourceRecordSets"] != 0 {
				t.Error("the batch reached Route 53")
			}
		})
	}
}

// A zone of 10,000 sets is 34 pages, and Route 53 allows 10 requests a second.
func TestABatchReadsALargeZoneWithTheFewestCalls(t *testing.T) {
	c := newCloud(zone)
	for i := range 3000 {
		c.zone(zone).sets = append(c.zone(zone).sets, xmlSet{Name: fmt.Sprintf("z%04d.example.com.", i), Type: "A", TTL: seconds(60), Values: []string{"192.0.2.1"}})
	}
	var creates []*adiv1.Change
	for i := range sdk.MaxChanges {
		creates = append(creates, create(address("many-"+strconv.Itoa(i), "192.0.2.1")))
	}
	wildcard := &adiv1.RecordSet{Name: "*." + zone, Type: "A", Ttl: 60, Values: []string{"192.0.2.1"}}
	for _, tc := range []struct {
		name    string
		changes []*adiv1.Change
		reads   int
	}{
		{"a few sets", []*adiv1.Change{create(wildcard), create(address("a", "192.0.2.1")), update(address("z0042", "192.0.2.1"), address("z0042", "192.0.2.2"))}, 3},
		{"the same again", []*adiv1.Change{create(wildcard), create(address("a", "192.0.2.1")), update(address("z0042", "192.0.2.1"), address("z0042", "192.0.2.2"))}, 3},
		{"the largest batch", creates, 11},
	} {
		c.calls["ListResourceRecordSets"] = 0
		if err := apply(t, c, tc.changes...); err != nil || c.calls["ListResourceRecordSets"] != tc.reads {
			t.Errorf("%s: got %v after %d reads, want success after %d", tc.name, err, c.calls["ListResourceRecordSets"], tc.reads)
		}
	}
	wantError(t, apply(t, c, create(address("z0042", "192.0.2.9"))), sdk.Conflict, false, "z0042.example.com")
}

func TestWhatAValueCannotExpressIsListedWithNone(t *testing.T) {
	c := newCloud(zone)
	held := c.zone(zone)
	held.put(xmlSet{Name: "alias.example.com.", Type: "A", AliasTarget: &xmlAlias{HostedZoneId: "Z2", DNSName: "x.cloudfront.net."}})
	held.put(xmlSet{Name: "latin1.example.com.", Type: "TXT", TTL: seconds(60), Values: []string{`"\351"`}})
	held.put(xmlSet{Name: `\344.example.com.`, Type: "A", TTL: seconds(60), Values: []string{"192.0.2.1"}})
	for _, id := range []string{"a", "b"} {
		held.put(xmlSet{Name: "split.example.com.", Type: "A", SetIdentifier: id, Weight: seconds(1), TTL: seconds(60), Values: []string{"192.0.2.1"}})
	}
	want := []*adiv1.RecordSet{
		{Name: `\344.example.com`, Type: "A", Ttl: 60, Values: []string{"192.0.2.1"}},
		{Name: "alias.example.com", Type: "A"},
		{Name: "latin1.example.com", Type: "TXT", Ttl: 60},
		{Name: "split.example.com", Type: "A", Ttl: 60},
	}
	got, err := list(t, c)
	if err != nil || !slices.EqualFunc(got, want, func(a, b *adiv1.RecordSet) bool { return proto.Equal(a, b) }) {
		t.Errorf("got %v, %v, want %v", got, err, want)
	}
	for _, name := range []string{"alias", "split"} {
		wantError(t, apply(t, c, remove(address(name, "192.0.2.1"))), sdk.Conflict, false, "can't express")
	}
}

func TestATextSurvivesItsEscapes(t *testing.T) {
	for name, text := range map[string]string{
		"quotes and backslashes": `a "b" \c\ \052`, "other bytes": "tab\tnew\nline \x7f é 日本", "nothing": "",
		"255 bytes": strings.Repeat("x", 255), "an escape at the cut": strings.Repeat("x", 254) + `"é"`,
	} {
		t.Run(name, func(t *testing.T) {
			value := quote(text)
			if !txtValue.MatchString(value) {
				t.Errorf("%s is not a TXT value", value)
			}
			if got := unquote(value); got != text {
				t.Errorf("%s reads as %q, want %q", value, got, text)
			}
		})
	}
}

func TestATypeRoute53LacksIsUnsupported(t *testing.T) {
	set := &adiv1.RecordSet{Name: "a." + zone, Type: "LOC", Values: []string{"52 22 23.000 N 4 53 32.000 E -2.00m"}}
	wantError(t, apply(t, newCloud(zone), create(set)), sdk.Unsupported, false, "no record type LOC")
}

func grant(t *testing.T, c *cloud, zone, principal string) error {
	t.Helper()
	_, err := connect(c).WriterGrant(t.Context(), &adiv1.WriterGrantRequest{Provider: account(), Zone: zone, Principal: principal})
	return err
}

func revoke(t *testing.T, c *cloud, principal string) error {
	t.Helper()
	_, err := connect(c).WriterRevoke(t.Context(), &adiv1.WriterRevokeRequest{Provider: account(), Zone: zone, Principal: principal})
	return err
}

func TestAGrantIsAnInlinePolicyForTheZone(t *testing.T) {
	c := newCloud(zone)
	c.addUser(principal)
	c.users[principal]["by-hand"] = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"route53:*","Resource":"*"}]}`
	if err := grant(t, c, zone, principal); err != nil {
		t.Fatal(err)
	}
	id := c.zone(zone).id
	want := `{"Version":"2012-10-17","Statement":[` +
		`{"Effect":"Allow","Action":["route53:ChangeResourceRecordSets","route53:ListResourceRecordSets"],"Resource":"arn:aws:route53:::hostedzone/` + id + `"},` +
		`{"Effect":"Allow","Action":["route53:ListHostedZonesByName"],"Resource":"*"}]}`
	if got := c.users[principal]["autark8s-dns-route53-"+id]; got != want || len(c.users[principal]) != 2 {
		t.Errorf("the user has %v, want the policy %s beside the one it had", c.users[principal], want)
	}
}

func TestAPrincipalIsAUserOfTheAccount(t *testing.T) {
	c := newCloud(zone)
	c.addUser(principal)
	for name, tc := range map[string]struct{ principal, want string }{
		"a name":                 {"writer", "not the ARN of an IAM user"},
		"a role":                 {"arn:aws:iam::" + accountID + ":role/writer", "not the ARN of an IAM user"},
		"no user's name":         {"arn:aws:iam::" + accountID + ":user/", "not the ARN of an IAM user"},
		"a missing user":         {"arn:aws:iam::" + accountID + ":user/gone", "the account has no IAM user"},
		"another account's user": {"arn:aws:iam::210987654321:user/dns/writer", "the account has no IAM user"},
	} {
		t.Run(name, func(t *testing.T) { wantError(t, grant(t, c, zone, tc.principal), sdk.InvalidArgument, false, tc.want) })
	}
	if len(c.users[principal]) != 0 {
		t.Errorf("the user got %v", c.users[principal])
	}
}

func TestAUserDeletedDuringTheCallIsAConflict(t *testing.T) {
	for _, before := range []string{"ListUserPolicies", "PutUserPolicy"} {
		t.Run(before, func(t *testing.T) {
			c := newCloud(zone)
			c.addUser(principal)
			c.beforeQuery = func(action string) {
				if action == before {
					delete(c.users, principal)
				}
			}
			wantError(t, grant(t, c, zone, principal), sdk.Conflict, false, "NoSuchEntity: The user with name writer cannot be found")
		})
	}
}

func TestRevokeTouchesNoNamesake(t *testing.T) {
	c := newCloud(zone)
	c.addUser(principal)
	if err := grant(t, c, zone, principal); err != nil {
		t.Fatal(err)
	}
	for _, other := range []string{"arn:aws:iam::210987654321:user/dns/writer", "arn:aws:iam::" + accountID + ":user/gone"} {
		if err := revoke(t, c, other); err != nil {
			t.Errorf("%s: %v", other, err)
		}
	}
	if len(c.users[principal]) != 1 {
		t.Error("the user lost its grant")
	}
	c.zones = nil
	if err := revoke(t, c, principal); err != nil {
		t.Errorf("in a missing zone: %v", err)
	}
}

func TestAUserHasRoomForSevenZones(t *testing.T) {
	c := newCloud()
	c.addUser(principal)
	for i := range 7 {
		name := fmt.Sprintf("z%d.example.com", i)
		c.addZone(name)
		if err := grant(t, c, name, principal); err != nil {
			t.Fatalf("zone %d: %v", i+1, err)
		}
	}
	c.addZone(zone)
	wantError(t, grant(t, c, zone, principal), sdk.InvalidArgument, false, "no room for a grant on example.com")
}

func TestAWSsErrors(t *testing.T) {
	for _, tc := range []struct {
		status    int
		code      string
		want      sdk.Code
		retryable bool
	}{
		{http.StatusForbidden, "InvalidClientTokenId", sdk.Unauthenticated, false},
		{http.StatusForbidden, "SignatureDoesNotMatch", sdk.Unauthenticated, false},
		{http.StatusForbidden, "AccessDenied", sdk.PermissionDenied, false},
		{http.StatusBadRequest, "Throttling", sdk.Unavailable, true},
		{http.StatusBadRequest, "PriorRequestNotComplete", sdk.Unavailable, true},
		{http.StatusServiceUnavailable, "ServiceUnavailable", sdk.Unavailable, true},
		{http.StatusTeapot, "Teapot", sdk.Internal, false},
	} {
		t.Run(tc.code, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newCloud(zone)
				c.refuse = &awsError{tc.status, tc.code, "sentinel-message"}
				start := time.Now()
				err := apply(t, c, create(address("a", "192.0.2.1")))
				wantError(t, err, tc.want, tc.retryable, tc.code)
				if took := time.Since(start); took > sdk.TimeLimit("records-apply") {
					t.Errorf("it took %s", took)
				}
				if quoted := strings.Contains(err.Error(), "sentinel-message"); quoted == (tc.want == sdk.Unauthenticated) {
					t.Errorf("%v: only a refused credential's message stays out", err)
				}
				// A deletion takes a missing zone for done, and nothing else.
				_, err = connect(c).ZoneDelete(t.Context(), &adiv1.ZoneDeleteRequest{Provider: account(), Zone: zone})
				wantError(t, err, tc.want, tc.retryable, tc.code)
			})
		})
	}
}

// refusing refuses a number of calls before it lets one through.
type refusing struct {
	*cloud
	times int
}

func (r *refusing) Do(request *http.Request) (*http.Response, error) {
	if r.times--; r.times >= 0 {
		return refusal(request, &awsError{http.StatusBadRequest, "Throttling", "Rate exceeded"}), nil
	}
	return r.cloud.Do(request)
}

func TestAThrottledCallGoesAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := driver("test", &refusing{newCloud(zone), 3})
		if _, err := adiv1.NewDriverClient(client.InProcess(d)).RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: account(), Zone: zone}); err != nil {
			t.Error(err)
		}
	})
}

// Route 53's refusal reaches the caller as itself, when slow answers leave no time for every retry. The waits between
// tries are random, so the call is made many times.
func TestAThrottledCallEndsInTimeToSaySo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for range 500 {
			c, start := newCloud(zone), time.Now()
			c.latency, c.refuse = 1500*time.Millisecond, &awsError{http.StatusBadRequest, "Throttling", "Rate exceeded"}
			wantError(t, apply(t, c, create(address("a", "192.0.2.1"))), sdk.Unavailable, true, "Throttling: Rate exceeded")
			if took := time.Since(start); took >= sdk.TimeLimit("records-apply") {
				t.Errorf("it took %s", took)
			}
		}
	})
}

func TestAFailedLoginIsTriedAgainOnlyByTheLogin(t *testing.T) {
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("token"), 0o600); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		const many = 1000
		r := &refusing{newCloud(zone), many}
		_, err := adiv1.NewDriverClient(client.InProcess(driver("test", r))).RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: federated(file), Zone: zone})
		wantError(t, err, sdk.Unavailable, true, "Throttling")
		if logins := many - r.times; logins != 3 {
			t.Errorf("the driver asked for the role %d times, want 3", logins)
		}
	})
}

// broken fails every call with no answer.
type broken struct{ calls int }

func (b *broken) Do(*http.Request) (*http.Response, error) {
	b.calls++
	return nil, errors.New("connection reset by peer")
}

func TestWithNoAnswerTheCallerMayTryAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &broken{}
		_, err := adiv1.NewDriverClient(client.InProcess(driver("test", b))).RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: account(), Zone: zone})
		wantError(t, err, sdk.Unavailable, true, "connection reset by peer")
		if b.calls < 2 {
			t.Errorf("the driver called AWS %d times, want more than once", b.calls)
		}
	})
}

func TestARegionThatCannotBeOneIsNotWorthAnotherTry(t *testing.T) {
	p := account()
	p.Settings.Fields["region"] = structpb.NewStringValue("eu central")
	_, err := connect(newCloud(zone)).RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: p, Zone: zone})
	if failure := sdk.AsError(err); failure == nil || failure.Retryable {
		t.Errorf("got %v, want an error that is not retryable", err)
	}
}

func TestTheAccountIsChecked(t *testing.T) {
	const either = "either access_key_id and secret_access_key, or role_arn and web_identity_token_file"
	role := map[string]string{"role_arn": "arn:aws:iam::" + accountID + ":role/dns", "web_identity_token_file": "/sentinel/path"}
	without := func(key string) func(*adiv1.Provider) {
		return func(p *adiv1.Provider) {
			if _, ok := p.Credentials[key]; !ok {
				p.Credentials = map[string]string{"role_arn": role["role_arn"], "web_identity_token_file": role["web_identity_token_file"]}
			}
			delete(p.Credentials, key)
		}
	}
	for name, tc := range map[string]struct {
		edit func(*adiv1.Provider)
		want string
	}{
		"a misspelt setting": {func(p *adiv1.Provider) { p.Settings.Fields["regoin"] = structpb.NewStringValue("x") }, `unknown field "regoin"`},
		"no credentials":     {func(p *adiv1.Provider) { p.Credentials = nil }, either},
		"two ways to log in": {func(p *adiv1.Provider) { p.Credentials["role_arn"] = role["role_arn"] }, either},
		"no access key id":   {without("access_key_id"), "the credential access_key_id is missing"},
		"no secret key":      {without("secret_access_key"), "the credential secret_access_key is missing"},
		"no role":            {without("role_arn"), "the credential role_arn is missing"},
		"no token file":      {without("web_identity_token_file"), "the credential web_identity_token_file is missing"},
		"a role by name": {func(p *adiv1.Provider) {
			p.Credentials = map[string]string{"role_arn": "dns", "web_identity_token_file": "/sentinel/path"}
		}, "the credential role_arn is not an ARN"},
	} {
		t.Run(name, func(t *testing.T) {
			p := account()
			tc.edit(p)
			_, err := connect(newCloud(zone)).RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: p, Zone: zone})
			wantError(t, err, sdk.InvalidArgument, false, tc.want)
			if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "/sentinel/path") {
				t.Errorf("%v holds a credential's value", err)
			}
		})
	}
}

func federated(file string) *adiv1.Provider {
	return &adiv1.Provider{Credentials: map[string]string{"role_arn": "arn:aws:iam::" + accountID + ":role/dns", "web_identity_token_file": file}}
}

func TestEveryDescribedKeyDecodes(t *testing.T) {
	conformance.Decodes(t, Driver("test").Description, &settings{}, &credentials{})
}

func TestDescribeWithEachWayToSignIn(t *testing.T) {
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("token"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := federated(file)
	p.Settings = &structpb.Struct{Fields: map[string]*structpb.Value{"region": structpb.NewStringValue("eu-central-1")}}
	d := client.InProcess(newCloud(zone).driver())
	conformance.Describe(t, d, p)
	conformance.Omissions(t, d, p)
	conformance.Omissions(t, d, account())
	got, err := adiv1.NewDriverClient(d).Describe(t.Context(), &adiv1.DescribeRequest{})
	if err != nil || got.GetCredentialGroups()[0].GetCredentials()[0].GetName() != "access_key_id" {
		t.Errorf("got %v, %v, want the access key offered first", got, err)
	}
}

func TestTheDefaultRegion(t *testing.T) {
	opened, err := newCloud(zone).driver().Open(t.Context(), nil, account().GetCredentials())
	if err != nil {
		t.Fatal(err)
	}
	if got := opened.(*provider).dns.Options().Region; got != "us-east-1" {
		t.Errorf("got the region %q, want us-east-1", got)
	}
}

func TestTheWebIdentityTokenIsReadOnEachLogin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, file := newCloud(zone), filepath.Join(t.TempDir(), "token")
		driver := connect(c)
		for _, token := range []string{"first", "rotated"} {
			if err := os.WriteFile(file, []byte(token+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if _, err := driver.RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: federated(file), Zone: zone}); err != nil {
					t.Fatal(err)
				}
			}
			// Past the session's hour.
			time.Sleep(2 * time.Hour)
		}
		if want := []string{"first", "rotated"}; !slices.Equal(c.tokens, want) {
			t.Errorf("the logins sent %q, want %q", c.tokens, want)
		}
	})
}

func TestAWebIdentityTokenThatCannotBeRead(t *testing.T) {
	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{
		filepath.Join(t.TempDir(), "missing"): "the file of the credential web_identity_token_file can't be read: no such file or directory",
		empty:                                 "the file of the credential web_identity_token_file is empty",
	} {
		_, err := connect(newCloud(zone)).RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: federated(file), Zone: zone})
		wantError(t, err, sdk.InvalidArgument, false, want)
		if strings.Contains(err.Error(), file) {
			t.Errorf("%v names the file", err)
		}
	}
}

func TestARefusedLogin(t *testing.T) {
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("sentinel-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		status    int
		code      string
		want      sdk.Code
		retryable bool
		text      string
	}{
		{http.StatusForbidden, "AccessDenied", sdk.Unauthenticated, false, "AWS refused to let the token take the role: AccessDenied: no"},
		{http.StatusBadRequest, "InvalidIdentityToken", sdk.Unauthenticated, false, "AWS refused to let the token take the role: InvalidIdentityToken: no"},
		{http.StatusServiceUnavailable, "ServiceUnavailable", sdk.Unavailable, true, "ServiceUnavailable"},
		{http.StatusBadRequest, "IDPCommunicationError", sdk.Unavailable, true, "IDPCommunicationError"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newCloud(zone)
				c.refuse = &awsError{tc.status, tc.code, "no"}
				_, err := connect(c).RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: federated(file), Zone: zone})
				wantError(t, err, tc.want, tc.retryable, tc.text)
				if strings.Contains(err.Error(), "sentinel-token") {
					t.Errorf("%v holds the token", err)
				}
			})
		})
	}
}

func TestListingWriterGrantsAcrossUserPages(t *testing.T) {
	for _, denied := range []bool{false, true} {
		c := newCloud(zone)
		c.page = 1
		c.denyAccountDetails = denied
		c.addUser(principal)
		c.addUser(foreign)
		c.users[foreign]["by-hand"] = policyDocument("aws", hostedZone{id: c.zone(zone).id})
		var details, individual int
		c.beforeQuery = func(action string) {
			switch action {
			case "GetAccountAuthorizationDetails":
				details++
			case "GetUserPolicy":
				individual++
			}
		}
		listed, err := connect(c).WriterGrantList(t.Context(), &adiv1.WriterGrantListRequest{Provider: account(), Zone: zone})
		grants := listed.GetGrants()
		if err != nil || len(grants) != 1 || grants[0].GetPrincipal() != foreign || !grants[0].GetForeign() {
			t.Fatalf("account details denied=%t: got %v, %v, want %s", denied, grants, err, foreign)
		}
		if !denied && (details != 2 || individual != 0) {
			t.Errorf("got %d account pages and %d individual reads, want two pages alone", details, individual)
		}
	}
}

func TestOneWriterWithBothGrants(t *testing.T) {
	c := newCloud(zone)
	c.addUser(principal)
	if err := grant(t, c, zone, principal); err != nil {
		t.Fatal(err)
	}
	c.users[principal]["by-hand"] = policyDocument("aws", hostedZone{id: c.zone(zone).id})
	check := func(wantForeign bool) {
		t.Helper()
		listed, err := connect(c).WriterGrantList(t.Context(), &adiv1.WriterGrantListRequest{Provider: account(), Zone: zone})
		grants := listed.GetGrants()
		if err != nil || len(grants) != 1 || grants[0].GetPrincipal() != principal || grants[0].GetForeign() != wantForeign {
			t.Fatalf("got %v, %v, want one grant for %s with foreign=%t", grants, err, principal, wantForeign)
		}
	}
	check(false)
	if err := revoke(t, c, principal); err != nil {
		t.Fatal(err)
	}
	check(true)
}
