// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package google

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/api/dns/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/adi/sdk/client"
	"github.com/a-h-i/autark8s/adi/sdk/conformance"
)

const (
	zone      = "example.com"
	principal = "writer@test-project.iam.gserviceaccount.com"
	foreign   = "foreign@test-project.iam.gserviceaccount.com"
)

func accountWith(t *testing.T, config map[string]any) *adiv1.Provider {
	t.Helper()
	given, err := structpb.NewStruct(map[string]any{"project_id": project})
	if err != nil {
		t.Fatal(err)
	}
	text, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	return &adiv1.Provider{Settings: given, Credentials: map[string]string{"credentials_json": string(text)}}
}

// accountOf logs in with a service account's key.
func accountOf(t *testing.T, email string) *adiv1.Provider {
	t.Helper()
	return accountWith(t, map[string]any{
		"type": "service_account", "client_email": email, "private_key": privateKey(), "private_key_id": "1", "token_uri": "https://oauth2.googleapis.com/token",
	})
}

// federated logs in with a token file, and as a service account when it is not empty.
func federated(t *testing.T, file, as string) *adiv1.Provider {
	t.Helper()
	return accountWith(t, externalAccount("//iam.googleapis.com/projects/1/locations/global/workloadIdentityPools/pool/providers/provider", file, as))
}

func connect(c *cloud) adiv1.DriverClient {
	return adiv1.NewDriverClient(client.InProcess(c.driver()))
}

func applyAs(t *testing.T, c *cloud, account *adiv1.Provider, changes ...*adiv1.Change) error {
	t.Helper()
	_, err := connect(c).RecordsApply(t.Context(), &adiv1.RecordsApplyRequest{Provider: account, Zone: zone, Changes: changes})
	return err
}

func apply(t *testing.T, c *cloud, changes ...*adiv1.Change) error {
	t.Helper()
	return applyAs(t, c, accountOf(t, admin), changes...)
}

func list(t *testing.T, c *cloud, account *adiv1.Provider) ([]*adiv1.RecordSet, error) {
	t.Helper()
	listed, err := connect(c).RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: account, Zone: zone})
	return listed.GetRecords(), err
}

func address(name, value string) *adiv1.RecordSet {
	return &adiv1.RecordSet{Name: name + "." + zone, Type: "A", Ttl: 60, Values: []string{value}}
}

func addressAtGoogle(name, value string) *dns.ResourceRecordSet {
	return &dns.ResourceRecordSet{Name: name + "." + zone + ".", Type: "A", Ttl: 60, Rrdatas: []string{value}}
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
	c := newCloud(zone)
	c.zone(zone).bind(adminRole, nil, "serviceAccount:"+foreign)
	conformance.Run(t, conformance.Setup{
		Driver: client.InProcess(c.driver()), Provider: accountOf(t, admin),
		Zone: zone, NewZone: "new." + zone, Principal: principal,
		ForeignPrincipal: foreign,
		ForeignHeld: func() bool {
			bindings := c.zone(zone).policy.Bindings
			return len(bindings) == 1 && slices.Equal(bindings[0].Members, []string{"serviceAccount:" + foreign})
		},
	})
}

func TestTheLargestBatchFitsInItsTimeLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newCloud(zone)
		c.latency = 400 * time.Millisecond
		var changes []*adiv1.Change
		for i := range sdk.MaxChanges {
			changes = append(changes, create(address("many-"+strconv.Itoa(i), "192.0.2.1")))
		}
		if err := apply(t, c, changes...); err != nil {
			t.Fatal(err)
		}
	})
}

func TestASetThatChangesDuringTheCall(t *testing.T) {
	old, wanted := address("a", "192.0.2.1"), address("a", "192.0.2.2")
	for name, tc := range map[string]struct {
		existing []*adiv1.Change
		change   *adiv1.Change
		// theirs is the value another writer leaves, or empty when it deletes the set.
		theirs string
		want   sdk.Code
	}{
		"a create finds another":          {nil, create(wanted), "192.0.2.9", sdk.Conflict},
		"a create finds itself":           {nil, create(wanted), "192.0.2.2", ""},
		"an update finds another":         {[]*adiv1.Change{create(old)}, update(old, wanted), "192.0.2.9", sdk.Conflict},
		"an update finds nothing":         {[]*adiv1.Change{create(old)}, update(old, wanted), "", sdk.Conflict},
		"a delete finds another":          {[]*adiv1.Change{create(old)}, remove(old), "192.0.2.9", sdk.Conflict},
		"a delete finds nothing":          {[]*adiv1.Change{create(old)}, remove(old), "", ""},
		"an update finds it made already": {[]*adiv1.Change{create(old)}, update(old, wanted), "192.0.2.2", ""},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCloud(zone)
			if err := apply(t, c, tc.existing...); err != nil {
				t.Fatal(err)
			}
			theirs := addressAtGoogle("a", tc.theirs)
			c.beforeWrite = func() {
				if tc.theirs == "" {
					delete(c.zone(zone).sets, keyOf(theirs))
				} else {
					c.zone(zone).put(theirs)
				}
			}
			switch err := apply(t, c, tc.change); tc.want {
			case "":
				if err != nil {
					t.Error(err)
				}
			default:
				wantError(t, err, tc.want, false, "a.example.com")
			}
			got := c.zone(zone).sets[keyOf(theirs)]
			if (got == nil) != (tc.theirs == "") || (got != nil && got.Rrdatas[0] != tc.theirs) {
				t.Errorf("the zone holds %v, want what the other writer left", got)
			}
		})
	}
}

func TestAChangeOfTheTTLDuringTheCallIsNoConflict(t *testing.T) {
	c := newCloud(zone)
	old, wanted := address("a", "192.0.2.1"), address("a", "192.0.2.2")
	if err := apply(t, c, create(old)); err != nil {
		t.Fatal(err)
	}
	theirs := addressAtGoogle("a", "192.0.2.1")
	theirs.Ttl = 999
	c.beforeWrite = func() { c.zone(zone).put(theirs) }
	if err := apply(t, c, update(old, wanted)); err != nil {
		t.Fatal(err)
	}
	if got := c.zone(zone).sets[keyOf(theirs)]; got.Rrdatas[0] != "192.0.2.2" || got.Ttl != 60 {
		t.Errorf("the zone holds %v, want the update", got)
	}
}

// refuseChanges answers every change, though what the zone lists is what the change expects.
func refuseChanges(refusal answer) func(*http.Request) *http.Response {
	return func(request *http.Request) *http.Response {
		if !isChange(request) {
			return nil
		}
		return refusal.response()
	}
}

func TestAChangeRefusedTwiceForNoReasonEnds(t *testing.T) {
	for _, refusal := range []answer{
		{http.StatusPreconditionFailed, "conditionNotMet", "Precondition not met"},
		{http.StatusNotFound, "notFound", "The resource does not exist."},
	} {
		synctest.Test(t, func(t *testing.T) {
			c := newCloud(zone)
			c.zone(zone).put(addressAtGoogle("a", "192.0.2.1"))
			changes := 0
			refuse := refuseChanges(refusal)
			c.refuse = func(request *http.Request) *http.Response {
				response := refuse(request)
				if response != nil {
					changes++
				}
				if changes > 10 {
					return answer{http.StatusForbidden, "forbidden", "Enough."}.response()
				}
				return response
			}
			wantError(t, apply(t, c, remove(address("a", "192.0.2.1"))), sdk.Unavailable, true, "the zone lists what the change expects")
			_, err := connect(c).ZoneDelete(t.Context(), &adiv1.ZoneDeleteRequest{Provider: accountOf(t, admin), Zone: zone})
			wantError(t, err, sdk.Unavailable, true, "emptying the zone example.com")
			if changes != 4 {
				t.Errorf("%d changes were sent, want each twice", changes)
			}
		})
	}
}

func TestAZoneWithRecordsItDoesNotListIsNotDeleted(t *testing.T) {
	c, deletes := newCloud(zone), 0
	c.refuse = func(request *http.Request) *http.Response {
		if request.Method != http.MethodDelete {
			return nil
		}
		if deletes++; deletes > 10 {
			return answer{http.StatusForbidden, "forbidden", "Enough."}.response()
		}
		return answer{http.StatusBadRequest, "containerNotEmpty", "It is not empty."}.response()
	}
	_, err := connect(c).ZoneDelete(t.Context(), &adiv1.ZoneDeleteRequest{Provider: accountOf(t, admin), Zone: zone})
	wantError(t, err, sdk.Unavailable, true, "says it holds records, and lists none")
	if deletes != 1 {
		t.Errorf("the zone was asked to go %d times, want once", deletes)
	}
}

func TestAZoneIsDeletedWhileItsRecordsChange(t *testing.T) {
	c := newCloud(zone)
	c.zone(zone).put(addressAtGoogle("a", "192.0.2.1"))
	c.zone(zone).put(addressAtGoogle("b", "192.0.2.1"))
	done := false
	c.refuse = func(request *http.Request) *http.Response {
		if isChange(request) && !done {
			done = true
			delete(c.zone(zone).sets, "a."+zone+"./A")
		}
		return nil
	}
	_, err := connect(c).ZoneDelete(t.Context(), &adiv1.ZoneDeleteRequest{Provider: accountOf(t, admin), Zone: zone})
	if err != nil || len(c.zones) != 0 || !done {
		t.Errorf("got %v with %d zones left", err, len(c.zones))
	}
}

func TestAZonesResourceNameThatAnotherZoneHasIsAConflict(t *testing.T) {
	c := newCloud()
	c.addZone(resourceName(zone), "other.example")
	_, err := connect(c).ZoneEnsure(t.Context(), &adiv1.ZoneEnsureRequest{Provider: accountOf(t, admin), Zone: zone})
	wantError(t, err, sdk.Conflict, false, resourceName(zone)+"' already exists")
}

func TestACNAMEBesideAnotherSetIsAConflict(t *testing.T) {
	c := newCloud(zone)
	alias := &adiv1.RecordSet{Name: "a." + zone, Type: "CNAME", Ttl: 60, Values: []string{"target.example.net"}}
	if err := apply(t, c, create(address("a", "192.0.2.1"))); err != nil {
		t.Fatal(err)
	}
	wantError(t, apply(t, c, create(alias)), sdk.Conflict, false, "may have either one CNAME")
}

func TestARoutingPolicyIsListedWithNoValuesAndKept(t *testing.T) {
	c := newCloud(zone)
	c.zone(zone).put(&dns.ResourceRecordSet{Name: "geo." + zone + ".", Type: "A", Ttl: 60, RoutingPolicy: &dns.RRSetRoutingPolicy{Wrr: &dns.RRSetRoutingPolicyWrrPolicy{}}})
	got, err := list(t, c, accountOf(t, admin))
	if want := (&adiv1.RecordSet{Name: "geo." + zone, Type: "A", Ttl: 60}); err != nil || len(got) != 1 || !proto.Equal(got[0], want) {
		t.Errorf("got %v, %v, want %v", got, err, want)
	}
	wantError(t, apply(t, c, remove(address("geo", "192.0.2.1"))), sdk.Conflict, false, "can't express")
}

func TestTextKeepsItsBytes(t *testing.T) {
	for _, text := range []string{"", "x" + strings.Repeat("é", 300), `a"b\c;d  e`, "tab\tnew\nline", "\x7f123"} {
		c := newCloud(zone)
		set := &adiv1.RecordSet{Name: "t." + zone, Type: "TXT", Ttl: 60, Values: []string{text}}
		if err := apply(t, c, create(set)); err != nil {
			t.Fatal(err)
		}
		for _, r := range c.zone(zone).sets["t."+zone+"./TXT"].Rrdatas[0] {
			if r < ' ' || r > '~' {
				t.Errorf("the data of %q holds %q, which is not printable ASCII", text, r)
			}
		}
		if got, err := list(t, c, accountOf(t, admin)); err != nil || len(got) != 1 || !proto.Equal(got[0], set) {
			t.Errorf("got %v, %v, want %v", got, err, set)
		}
	}
}

func TestTextThatIsWrittenOtherwise(t *testing.T) {
	for data, want := range map[string][]string{
		`unquoted`:      {"unquoted"},
		`"two" "parts"`: {"twoparts"},
		`"\195\169"`:    {"é"},
		`"\255"`:        nil,
	} {
		c := newCloud(zone)
		c.zone(zone).put(&dns.ResourceRecordSet{Name: "t." + zone + ".", Type: "TXT", Ttl: 60, Rrdatas: []string{data}})
		if got, err := list(t, c, accountOf(t, admin)); err != nil || len(got) != 1 || !slices.Equal(got[0].GetValues(), want) {
			t.Errorf("%s: got %v, %v, want the values %q", data, got, err, want)
		}
	}
}

// Cloud DNS may give a value back in another spelling than it got.
func TestAnotherSpellingIsTheSameRecord(t *testing.T) {
	for kind, spellings := range map[string][]string{
		"AAAA":     {"2001:db8::1", "2001:DB8:0::1"},
		"ALIAS":    {"target.example.net", "Target.Example.NET."},
		"DS":       {"31523 8 1 c8761ba5defc26ac7b78e076d7c47fa9f86b9fba", "31523 8 1 C8761BA5DEFC26AC7B78 E076D7C47FA9F86B9FBA"},
		"SSHFP":    {"1 1 c8761ba5defc26ac7b78e076d7c47fa9f86b9fba", "1 1 C8761BA5DEFC26AC7B78E076D7C47FA9F86B9FBA"},
		"TLSA":     {"3 1 1 abcdef", "3 1 1 ABCDEF"},
		"HTTPS":    {"1 . alpn=h2,h3 port=443 ipv6hint=2001:db8::1", `1 . ipv6hint="2001:DB8::1" port="443" alpn="h2,h3"`},
		"SVCB":     {"1 svc.example.net alpn=dot", `1 Svc.Example.net. ALPN="dot"`},
		"IPSECKEY": {"10 3 2 gw.example.net AQNRU3mG", "10 3 2 GW.example.net. AQNR U3mG"},
		"NAPTR":    {`100 10 "u" "E2U+sip" "!^(.*)$!sip:\\1@example.com!" .`, `100 10 u E2U+sip "!^(.*)$!sip:\\1@example.com!" .`},
	} {
		t.Run(kind, func(t *testing.T) {
			for i, atGoogle := range spellings {
				given := spellings[1-i]
				c := newCloud(zone)
				c.zone(zone).put(&dns.ResourceRecordSet{Name: "a." + zone + ".", Type: kind, Ttl: 60, Rrdatas: []string{atGoogle}})
				set := &adiv1.RecordSet{Name: "a." + zone, Type: kind, Ttl: 60, Values: []string{given}}
				if err := apply(t, c, create(set)); err != nil || c.changes != 0 {
					t.Errorf("creating %s over %s: got %v and %d changes, want success and none", given, atGoogle, err, c.changes)
				}
				if got, err := list(t, c, accountOf(t, admin)); err != nil || len(got) != 1 || got[0].GetValues()[0] != spellings[0] {
					t.Errorf("%s is listed as %v, %v, want %s", atGoogle, got, err, spellings[0])
				}
				if err := apply(t, c, remove(set)); err != nil || c.changes != 1 {
					t.Errorf("deleting %s as %s: got %v and %d changes", atGoogle, given, err, c.changes)
				}
			}
		})
	}
}

func TestHostsInOtherTypesHaveNoTrailingDot(t *testing.T) {
	c := newCloud(zone)
	for kind, pair := range map[string][2]string{
		"HTTPS": {`1 target.example.net alpn=h2`, `1 target.example.net. alpn=h2`},
		"SVCB":  {`1 .`, `1 .`},
		"NAPTR": {`100 10 "S" "SIP+D2U" "" _sip._udp.example.net`, `100 10 "S" "SIP+D2U" "" _sip._udp.example.net.`},
		"SSHFP": {`1 1 abcd`, `1 1 abcd`},
	} {
		set := &adiv1.RecordSet{Name: strings.ToLower(kind) + "." + zone, Type: kind, Ttl: 60, Values: []string{pair[0]}}
		if err := apply(t, c, create(set)); err != nil {
			t.Fatal(err)
		}
		if got := c.zone(zone).sets[set.GetName()+"./"+kind].Rrdatas[0]; got != pair[1] {
			t.Errorf("%s: Cloud DNS got %q, want %q", kind, got, pair[1])
		}
		if err := apply(t, c, remove(set)); err != nil {
			t.Errorf("%s: deleting the set as it was made: %v", kind, err)
		}
	}
}

func TestATypeCloudDNSLacksIsUnsupported(t *testing.T) {
	set := &adiv1.RecordSet{Name: "a." + zone, Type: "LOC", Values: []string{"x"}}
	wantError(t, apply(t, newCloud(zone), create(set)), sdk.Unsupported, false, "writes no record type LOC")
}

func TestZonesWithOneDNSName(t *testing.T) {
	t.Run("a private one is not seen", func(t *testing.T) {
		c := newCloud(zone)
		c.addZone("internal", zone).Visibility = "private"
		if err := apply(t, c, create(address("a", "192.0.2.1"))); err != nil || len(c.zones["internal"].sets) != 2 {
			t.Errorf("got %v, want success and the private zone untouched", err)
		}
	})
	t.Run("two public ones are refused", func(t *testing.T) {
		c := newCloud(zone)
		c.addZone("by-hand", zone)
		_, err := list(t, c, accountOf(t, admin))
		wantError(t, err, sdk.Conflict, false, "more than one public zone example.com: "+resourceName(zone)+" and by-hand")
	})
	t.Run("one made during the call is not ours", func(t *testing.T) {
		c := newCloud()
		c.beforeWrite = func() { c.addZone(resourceName(zone), zone) }
		got, err := connect(c).ZoneEnsure(t.Context(), &adiv1.ZoneEnsureRequest{Provider: accountOf(t, admin), Zone: zone})
		if err != nil || got.GetCreated() || len(got.GetZone().GetNameServers()) != 2 {
			t.Errorf("got %v, %v, want the other's zone with created false", got, err)
		}
	})
}

func TestAZonesResourceName(t *testing.T) {
	valid := func(name string) bool {
		return len(name) <= maxResourceName && !notInResourceName.MatchString(strings.ReplaceAll(name, "-", "")) && !strings.HasSuffix(name, "-")
	}
	if got := resourceName("ci.infra.example.com"); !strings.HasPrefix(got, "autark8s-ci-infra-example-com-") || !valid(got) {
		t.Errorf("got %s", got)
	}
	seen := map[string]string{}
	long := strings.Repeat("a", 45) + "." + strings.Repeat("b", 60) + ".example.com"
	for _, name := range []string{"a-b.example.com", "a.b.example.com", "_x.example.com", "0/25.2.0.192.in-addr.arpa", long, "c." + long, strings.Repeat("a", 44) + ".com"} {
		got := resourceName(name)
		if !valid(got) || seen[got] != "" {
			t.Errorf("%s: %s is not valid, or also the name of %q", name, got, seen[got])
		}
		seen[got] = name
	}
}

func TestAZoneIsDeletedWithMoreRecordsThanAChangeHolds(t *testing.T) {
	c := newCloud(zone)
	for i := range 2*maxDeletions + 1 {
		c.zone(zone).put(addressAtGoogle("many-"+strconv.Itoa(i), "192.0.2.1"))
	}
	_, err := connect(c).ZoneDelete(t.Context(), &adiv1.ZoneDeleteRequest{Provider: accountOf(t, admin), Zone: zone})
	if err != nil || len(c.zones) != 0 {
		t.Errorf("got %v with %d zones left", err, len(c.zones))
	}
}

func grant(t *testing.T, c *cloud, principal string) error {
	t.Helper()
	_, err := connect(c).WriterGrant(t.Context(), &adiv1.WriterGrantRequest{Provider: accountOf(t, admin), Zone: zone, Principal: principal})
	return err
}

func revoke(t *testing.T, c *cloud, principal string) error {
	t.Helper()
	_, err := connect(c).WriterRevoke(t.Context(), &adiv1.WriterRevokeRequest{Provider: accountOf(t, admin), Zone: zone, Principal: principal})
	return err
}

func grants(t *testing.T, c *cloud) []string {
	t.Helper()
	listed, err := connect(c).WriterGrantList(t.Context(), &adiv1.WriterGrantListRequest{Provider: accountOf(t, admin), Zone: zone})
	if err != nil {
		t.Fatal(err)
	}
	var principals []string
	for _, grant := range listed.GetGrants() {
		principals = append(principals, grant.GetPrincipal())
	}
	return principals
}

func TestAGrantLetsAWriterWriteItsZoneAndNothingElse(t *testing.T) {
	c := newCloud(zone, "other.example")
	writer := accountOf(t, principal)
	_, err := list(t, c, writer)
	wantError(t, err, sdk.PermissionDenied, false, "roles/dns.reader on the project")
	if err := grant(t, c, principal); err != nil {
		t.Fatal(err)
	}
	if err := applyAs(t, c, writer, create(address("a", "192.0.2.1"))); err != nil {
		t.Errorf("writing as the writer: %v", err)
	}
	if got, err := list(t, c, writer); err != nil || len(got) != 1 {
		t.Errorf("listing as the writer: got %v, %v", got, err)
	}
	d := connect(c)
	_, err = d.ZoneDelete(t.Context(), &adiv1.ZoneDeleteRequest{Provider: writer, Zone: zone})
	wantError(t, err, sdk.PermissionDenied, false, "deleting the zone example.com")
	if len(c.zone(zone).sets) != 3 {
		t.Error("the refused deletion took the zone's records")
	}
	_, err = d.WriterGrant(t.Context(), &adiv1.WriterGrantRequest{Provider: writer, Zone: zone, Principal: foreign})
	wantError(t, err, sdk.PermissionDenied, false, "who may write the zone example.com")
	_, err = d.RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: writer, Zone: "other.example"})
	wantError(t, err, sdk.PermissionDenied, false, "other.example")
}

func TestABindingWithOurTitleAndMoreRightsIsNotOurs(t *testing.T) {
	c := newCloud(zone)
	c.zone(zone).bind(adminRole, &dns.Expr{Title: grantMark, Expression: "true"}, "serviceAccount:"+foreign)
	c.zone(zone).bind("roles/dns.reader", &dns.Expr{Title: grantMark, Expression: writerBindings[1].condition}, "serviceAccount:"+foreign)
	c.zone(zone).bind("roles/owner", &dns.Expr{Title: grantMark, Expression: writerBindings[0].condition}, "serviceAccount:"+foreign)
	if got := grants(t, c); len(got) != 0 {
		t.Errorf("the grants are %v, want none", got)
	}
	if err := grant(t, c, principal); err != nil {
		t.Fatal(err)
	}
	if got := grants(t, c); !slices.Equal(got, []string{principal}) {
		t.Errorf("the grants are %v, want the one made", got)
	}
	if err := revoke(t, c, foreign); err != nil {
		t.Fatal(err)
	}
	for _, binding := range c.zone(zone).policy.Bindings {
		edited := binding.Condition.Expression == "true" || binding.Role == "roles/owner"
		if want := []string{"serviceAccount:" + foreign}; edited && !slices.Equal(binding.Members, want) {
			t.Errorf("the edited binding of %s holds %v, want %v", binding.Role, binding.Members, want)
		}
	}
}

func TestHalfAGrantIsNotOneAndIsCompleted(t *testing.T) {
	for _, half := range writerBindings {
		c := newCloud(zone)
		c.zone(zone).bind(half.role, &dns.Expr{Title: grantMark, Expression: half.condition}, "serviceAccount:"+principal)
		if got := grants(t, c); len(got) != 0 {
			t.Errorf("with only %s the grants are %v, want none", half.role, got)
		}
		if err := grant(t, c, principal); err != nil {
			t.Fatal(err)
		}
		if got := grants(t, c); !slices.Equal(got, []string{principal}) || len(c.zone(zone).policy.Bindings) != 2 {
			t.Errorf("the grants are %v in %d bindings, want the principal in 2", got, len(c.zone(zone).policy.Bindings))
		}
	}
}

func TestAGrantMadeDuringTheCallIsKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, start := newCloud(zone), time.Now()
		c.beforeWrite = func() { c.zone(zone).bind("roles/dns.reader", nil, "user:someone@example.com") }
		if err := grant(t, c, principal); err != nil {
			t.Fatal(err)
		}
		if got := c.zone(zone).policy.Bindings; len(got) != 3 || got[0].Members[0] != "user:someone@example.com" || !slices.Equal(grants(t, c), []string{principal}) {
			t.Errorf("got %d bindings and the grants %v, want the other's and both of the driver's", len(got), grants(t, c))
		}
		if took := time.Since(start); took > time.Second {
			t.Errorf("it took %s, want the policy read again after one refusal", took)
		}
	})
}

func TestAGrantEndsWithinItsTimeLimitWhileCloudDNSFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, start, writes := newCloud(zone), time.Now(), 0
		c.refuse = func(request *http.Request) *http.Response {
			if !strings.HasSuffix(request.URL.Path, ":setIamPolicy") {
				return nil
			}
			writes++
			return answer{http.StatusInternalServerError, "backendError", "Internal error encountered."}.response()
		}
		wantError(t, grant(t, c, principal), sdk.Unavailable, true, "Internal error encountered. (backendError)")
		if took := time.Since(start); took > sdk.TimeLimit("writer-grant") || writes > 10 {
			t.Errorf("%d writes in %s, want growing pauses within the time limit", writes, took)
		}
	})
}

func TestRevokeTakesOnlyTheDriversBindings(t *testing.T) {
	c := newCloud(zone)
	if err := errors.Join(grant(t, c, principal), grant(t, c, foreign)); err != nil {
		t.Fatal(err)
	}
	c.zone(zone).bind(adminRole, &dns.Expr{Title: "by hand", Expression: writerBindings[0].condition}, "serviceAccount:"+principal)
	if err := revoke(t, c, principal); err != nil {
		t.Fatal(err)
	}
	if got := c.zone(zone).policy.Bindings; len(got) != 3 || !slices.Equal(got[2].Members, []string{"serviceAccount:" + principal}) || !slices.Equal(grants(t, c), []string{foreign}) {
		t.Errorf("got %d bindings and the grants %v, want the one made by hand and the other writer's", len(got), grants(t, c))
	}
}

func TestADeletedServiceAccount(t *testing.T) {
	c := newCloud(zone)
	if err := grant(t, c, principal); err != nil {
		t.Fatal(err)
	}
	for _, binding := range c.zone(zone).policy.Bindings {
		binding.Members = []string{"deleted:serviceAccount:" + principal + "?uid=123"}
	}
	if got := grants(t, c); len(got) != 0 {
		t.Errorf("the grants are %v, want none", got)
	}
	if err := revoke(t, c, principal); err != nil || len(c.zone(zone).policy.Bindings) != 0 {
		t.Errorf("got %v with %d bindings left, want none", err, len(c.zone(zone).policy.Bindings))
	}
}

func TestAPrincipalIsAServiceAccountsEmail(t *testing.T) {
	for _, principal := range []string{"writer", "user:someone@example.com", "someone@example.com", "serviceAccount:" + principal} {
		wantError(t, grant(t, newCloud(zone), principal), sdk.InvalidArgument, false, "service account's email")
	}
}

func TestRevokeInAMissingZoneSucceeds(t *testing.T) {
	if err := revoke(t, newCloud(), principal); err != nil {
		t.Error(err)
	}
}

func TestGooglesErrors(t *testing.T) {
	for _, tc := range []struct {
		answer
		want      sdk.Code
		retryable bool
	}{
		{answer{http.StatusUnauthorized, "authError", "Invalid Credentials"}, sdk.Unauthenticated, false},
		{answer{http.StatusForbidden, "accessNotConfigured", "Cloud DNS API has not been used"}, sdk.PermissionDenied, false},
		{answer{http.StatusForbidden, "rateLimitExceeded", "Rate Limit Exceeded"}, sdk.Unavailable, true},
		{answer{http.StatusForbidden, "userRateLimitExceeded", "User Rate Limit Exceeded"}, sdk.Unavailable, true},
		{answer{http.StatusTooManyRequests, "rateLimitExceeded", "Too Many Requests"}, sdk.Unavailable, true},
		{answer{http.StatusServiceUnavailable, "backendError", "Backend Error"}, sdk.Unavailable, true},
		{answer{http.StatusTeapot, "teapot", "Teapot"}, sdk.Internal, false},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, start := newCloud(zone), time.Now()
				c.refuse = func(request *http.Request) *http.Response {
					if request.URL.Host != "dns.googleapis.com" {
						return nil
					}
					return tc.answer.response()
				}
				wantError(t, apply(t, c, create(address("a", "192.0.2.1"))), tc.want, tc.retryable, tc.message+" ("+tc.reason+")")
				if took := time.Since(start); (took > 0) != tc.retryable || took > sdk.TimeLimit("records-apply") {
					t.Errorf("it took %s, want tries within the time limit only where one could succeed", took)
				}
				_, err := connect(c).ZoneDelete(t.Context(), &adiv1.ZoneDeleteRequest{Provider: accountOf(t, admin), Zone: zone})
				wantError(t, err, tc.want, tc.retryable, tc.reason)
			})
		})
	}
}

// refuseOnce answers the first call that a function picks.
func refuseOnce(status int, header http.Header, picks func(*http.Request) bool) func(*http.Request) *http.Response {
	done := false
	return func(request *http.Request) *http.Response {
		if done || !picks(request) {
			return nil
		}
		done = true
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader("<html>Too Many Requests</html>"))}
	}
}

func isChange(request *http.Request) bool { return strings.HasSuffix(request.URL.Path, "/changes") }

func TestAThrottledChangeGoesAgainWithItsBody(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, start := newCloud(zone), time.Now()
		c.refuse = refuseOnce(http.StatusTooManyRequests, http.Header{"Retry-After": {"3"}}, isChange)
		if err := apply(t, c, create(address("a", "192.0.2.1"))); err != nil {
			t.Fatal(err)
		}
		if took := time.Since(start); took < 3*time.Second || c.changes != 1 {
			t.Errorf("%d changes after %s, want 1 after the 3 seconds Google asked for", c.changes, took)
		}
	})
}

func TestAWaitOverTheTimeLimitFailsAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, start := newCloud(zone), time.Now()
		c.refuse = refuseOnce(http.StatusTooManyRequests, http.Header{"Retry-After": {"60"}}, isChange)
		wantError(t, apply(t, c, create(address("a", "192.0.2.1"))), sdk.Unavailable, true, "Too Many Requests (HTTP 429)")
		if took := time.Since(start); took > 0 {
			t.Errorf("it took %s", took)
		}
	})
}

// A change can be made although its answer is lost.
func TestAChangeMadeWithoutAnAnswerSucceeds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newCloud(zone)
		c.refuse = refuseOnce(http.StatusBadGateway, nil, func(request *http.Request) bool {
			if !isChange(request) {
				return false
			}
			c.zone(zone).put(addressAtGoogle("a", "192.0.2.1"))
			return true
		})
		if err := apply(t, c, create(address("a", "192.0.2.1"))); err != nil {
			t.Error(err)
		}
	})
}

func TestTheAccountIsChecked(t *testing.T) {
	const sentinel = "sentinel-value"
	config := func(text string) func(*adiv1.Provider) {
		return func(p *adiv1.Provider) { p.Credentials["credentials_json"] = text }
	}
	for name, tc := range map[string]struct {
		edit func(*adiv1.Provider)
		want string
	}{
		"a missing setting":     {func(p *adiv1.Provider) { delete(p.Settings.Fields, "project_id") }, "the setting project_id is missing"},
		"a misspelt setting":    {func(p *adiv1.Provider) { p.Settings.Fields["project"] = structpb.NewStringValue("x") }, `unknown field "project"`},
		"another project":       {func(p *adiv1.Provider) { p.Settings.Fields["project_id"] = structpb.NewStringValue("other") }, "there is no project other"},
		"a missing credential":  {func(p *adiv1.Provider) { delete(p.Credentials, "credentials_json") }, "the credential credentials_json is missing"},
		"not JSON":              {config(sentinel), "is not a JSON object"},
		"another type":          {config(`{"type": "authorized_user", "refresh_token": "` + sentinel + `"}`), "must be service_account or external_account"},
		"another source":        {config(`{"type": "external_account", "credential_source": {"url": "` + sentinel + `"}}`), "must be a file"},
		"an incomplete account": {config(`{"type": "external_account", "subject_token_type": "` + sentinel + `"}`), "is not a complete external_account configuration"},
		"an unreadable key":     {config(`{"type": "service_account", "client_email": "a", "private_key": "` + sentinel + `"}`), "the key or the token of credentials_json can't be read"},
	} {
		t.Run(name, func(t *testing.T) {
			p := accountOf(t, admin)
			tc.edit(p)
			_, err := list(t, newCloud(zone), p)
			wantError(t, err, sdk.InvalidArgument, false, tc.want)
			if strings.Contains(err.Error(), sentinel) {
				t.Errorf("%v holds a credential's value", err)
			}
		})
	}
}

func TestLogin(t *testing.T) {
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("token"), 0o600); err != nil {
		t.Fatal(err)
	}
	refusal := map[string]string{"error": "invalid_grant", "error_description": "The account is gone."}
	for name, tc := range map[string]struct {
		account   *adiv1.Provider
		refusal   *http.Response
		want      sdk.Code
		retryable bool
		text      string
	}{
		"a key is refused":    {accountOf(t, admin), reply(http.StatusBadRequest, refusal), sdk.Unauthenticated, false, "Google refused the account: The account is gone."},
		"a token is refused":  {federated(t, file, ""), reply(http.StatusBadRequest, refusal), sdk.Unauthenticated, false, "Google refused the account: The account is gone."},
		"a key, while down":   {accountOf(t, admin), reply(http.StatusServiceUnavailable, ""), sdk.Unavailable, true, "for now"},
		"a token, while down": {federated(t, file, ""), reply(http.StatusServiceUnavailable, ""), sdk.Unavailable, true, "for now"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newCloud(zone)
				body, _ := io.ReadAll(tc.refusal.Body)
				c.refuse = func(request *http.Request) *http.Response {
					if request.URL.Host == "dns.googleapis.com" {
						return nil
					}
					return &http.Response{StatusCode: tc.refusal.StatusCode, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(body)))}
				}
				_, err := list(t, c, tc.account)
				wantError(t, err, tc.want, tc.retryable, tc.text)
			})
		})
	}
}

func TestEveryDescribedKeyDecodes(t *testing.T) {
	conformance.Decodes(t, Driver("test").Description, &settings{}, &credentials{})
}

func TestDescribeWithAnExternalAccount(t *testing.T) {
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("token"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := client.InProcess(newCloud(zone).driver())
	conformance.Describe(t, d, federated(t, file, ""))
	conformance.Omissions(t, d, federated(t, file, ""))
	got, err := adiv1.NewDriverClient(d).Describe(t.Context(), &adiv1.DescribeRequest{})
	if err != nil || !got.GetCredentials()[0].GetMultiline() {
		t.Errorf("got %v, %v, want credentials_json to take several lines", got, err)
	}
}

func TestTheTokenFileIsReadOnEachLogin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newCloud(zone)
		driver := connect(c)
		file := filepath.Join(t.TempDir(), "token")
		for _, token := range []string{"first", "rotated"} {
			if err := os.WriteFile(file, []byte(token+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if _, err := driver.RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: federated(t, file, ""), Zone: zone}); err != nil {
					t.Fatal(err)
				}
			}
			// Past the access token's hour.
			time.Sleep(2 * time.Hour)
		}
		if want := []string{"first", "rotated"}; !slices.Equal(c.subjectTokens, want) {
			t.Errorf("the logins sent %q, want %q", c.subjectTokens, want)
		}
	})
}

func TestATokenFileThatCannotBeRead(t *testing.T) {
	file := filepath.Join(t.TempDir(), "missing")
	_, err := list(t, newCloud(zone), federated(t, file, ""))
	wantError(t, err, sdk.InvalidArgument, false, "the token file that credentials_json names can't be read: no such file or directory")
	if strings.Contains(err.Error(), file) {
		t.Errorf("%v names the file", err)
	}
}

func TestOneWriterWithBothGrants(t *testing.T) {
	c := newCloud(zone)
	if err := grant(t, c, principal); err != nil {
		t.Fatal(err)
	}
	c.zone(zone).bind(adminRole, nil, memberPrefix+principal, "user:someone@example.com")
	check := func(wantForeign bool) {
		t.Helper()
		listed, err := connect(c).WriterGrantList(t.Context(), &adiv1.WriterGrantListRequest{Provider: accountOf(t, admin), Zone: zone})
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
