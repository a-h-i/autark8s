// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cloudflare

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/adi/sdk/client"
	"github.com/a-h-i/autark8s/adi/sdk/conformance"
)

const testZone = "example.com"

func account(token string) *adiv1.Provider {
	return &adiv1.Provider{Credentials: map[string]string{"api_token": token}}
}

func (c *cloud) client() adiv1.DriverClient {
	return adiv1.NewDriverClient(client.InProcess(driver("test", c)))
}

func (c *cloud) apply(t *testing.T, changes ...*adiv1.Change) error {
	t.Helper()
	_, err := c.client().RecordsApply(t.Context(), &adiv1.RecordsApplyRequest{Provider: account(goodToken), Zone: testZone, Changes: changes})
	return err
}

func (c *cloud) listed(t *testing.T, name, kind string) *adiv1.RecordSet {
	t.Helper()
	response, err := c.client().RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: account(goodToken), Zone: testZone})
	if err != nil {
		t.Fatal(err)
	}
	for _, set := range response.GetRecords() {
		if set.GetName() == name && set.GetType() == kind {
			return set
		}
	}
	return nil
}

func set(name, kind string, ttl uint32, values ...string) *adiv1.RecordSet {
	return &adiv1.RecordSet{Name: name + "." + testZone, Type: kind, Ttl: ttl, Values: values}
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
		t.Errorf("got %v, want the code %s, retryable %t, and %q in the message", err, code, retryable, text)
	}
	if err != nil && strings.Contains(err.Error(), "sentinel") {
		t.Errorf("the error holds the token: %v", err)
	}
}

func wantSet(t *testing.T, got, want *adiv1.RecordSet) {
	t.Helper()
	if !proto.Equal(got, want) {
		t.Errorf("got the set %v, want %v", got, want)
	}
}

func TestConformance(t *testing.T) {
	conformance.Run(t, conformance.Setup{Driver: client.InProcess(driver("test", newCloud(testZone))), Provider: account(goodToken), Zone: testZone})
}

func TestOmissions(t *testing.T) {
	conformance.Omissions(t, client.InProcess(driver("test", newCloud(testZone))), account(goodToken))
}

func TestOwnershipNames(t *testing.T) {
	ownershipNames(t, client.InProcess(driver("test", newCloud(testZone))), account(goodToken), testZone)
}

func TestAnInvalidAccountIsRefused(t *testing.T) {
	unknown, err := structpb.NewStruct(map[string]any{"account_id": "x"})
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		account *adiv1.Provider
		text    string
	}{
		"a token with a line break": {account("sentinel\n"), "a line break"},
		"no token":                  {account(""), "api_token is missing"},
		"a setting unknown":         {&adiv1.Provider{Settings: unknown, Credentials: map[string]string{"api_token": goodToken}}, "account_id"},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCloud(testZone)
			_, err := c.client().RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: tc.account, Zone: testZone})
			wantError(t, err, sdk.InvalidArgument, false, tc.text)
			if c.calls > 0 {
				t.Error("Cloudflare was called")
			}
		})
	}
}

func TestAnUpdateKeepsWhatAPersonSetOnARecord(t *testing.T) {
	c := newCloud(testZone)
	for _, address := range []string{"192.0.2.1", "192.0.2.2"} {
		c.put(fakeRecord{Name: "www.example.com", Type: "A", Content: address, Proxied: true, Comment: "ours", Tags: []string{"team:web"}})
	}
	from, to := set("www", "A", 300, "192.0.2.1", "192.0.2.2"), set("www", "A", 300, "192.0.2.2", "192.0.2.3")
	wantSet(t, c.listed(t, "www.example.com", "A"), from)
	if err := c.apply(t, update(from, to)); err != nil {
		t.Fatal(err)
	}
	wantSet(t, c.listed(t, "www.example.com", "A"), to)
	for _, r := range c.get("www.example.com", "A") {
		if !r.Proxied || r.Comment != "ours" || !slices.Equal(r.Tags, []string{"team:web"}) {
			t.Errorf("the record is now %+v", r)
		}
	}
}

func TestAProxiedSetStaysProxiedWhenItsRecordsAreReplacedOneByOne(t *testing.T) {
	c := newCloud(testZone)
	c.put(fakeRecord{Name: "www.example.com", Type: "A", Content: "192.0.2.1", Proxied: true})
	first, both, second := set("www", "A", 300, "192.0.2.1"), set("www", "A", 300, "192.0.2.1", "192.0.2.2"), set("www", "A", 300, "192.0.2.2")
	for _, change := range []*adiv1.Change{update(first, both), update(both, second)} {
		if err := c.apply(t, change); err != nil {
			t.Fatal(err)
		}
	}
	if left := c.get("www.example.com", "A"); len(left) != 1 || left[0].Content != "192.0.2.2" || !left[0].Proxied {
		t.Errorf("the zone holds %+v, want 192.0.2.2 proxied", left)
	}
}

func TestANewRecordIsNotProxied(t *testing.T) {
	c := newCloud(testZone)
	if err := c.apply(t, create(set("www", "A", 300, "192.0.2.1"))); err != nil {
		t.Fatal(err)
	}
	if made := c.get("www.example.com", "A"); len(made) != 1 || made[0].Proxied || made[0].TTL != 300 {
		t.Errorf("the zone holds %+v", made)
	}
}

func TestAProxiedSetTakesNoOtherTTL(t *testing.T) {
	c := newCloud(testZone)
	c.put(fakeRecord{Name: "www.example.com", Type: "A", Content: "192.0.2.1", Proxied: true})
	err := c.apply(t, update(set("www", "A", 300, "192.0.2.1"), set("www", "A", 60, "192.0.2.1")))
	wantError(t, err, sdk.Conflict, false, "proxied")
	if len(c.batches) > 0 {
		t.Errorf("sent %+v", c.batches)
	}
}

func TestASetWithOneProxiedRecordIsListedAsProxied(t *testing.T) {
	c := newCloud(testZone)
	c.put(fakeRecord{Name: "www.example.com", Type: "A", Content: "192.0.2.1", Proxied: true})
	c.put(fakeRecord{Name: "www.example.com", Type: "A", Content: "192.0.2.2", TTL: 60})
	wantSet(t, c.listed(t, "www.example.com", "A"), set("www", "A", 300, "192.0.2.1", "192.0.2.2"))
}

func TestAChangeThatEndsTheProxyingOfWhatStaysIsRefused(t *testing.T) {
	proxied := fakeRecord{Name: "www.example.com", Type: "A", Content: "192.0.2.1", Proxied: true}
	for name, tc := range map[string]struct {
		stays  fakeRecord
		change *adiv1.Change
	}{
		"in one set": {
			fakeRecord{Name: "www.example.com", Type: "A", Content: "192.0.2.2"},
			update(set("www", "A", 300, "192.0.2.1", "192.0.2.2"), set("www", "A", 300, "192.0.2.2")),
		},
		"across A and AAAA": {fakeRecord{Name: "www.example.com", Type: "AAAA", Content: "2001:db8::1"}, remove(set("www", "A", 300, "192.0.2.1"))},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCloud(testZone)
			c.put(proxied)
			c.put(tc.stays)
			wantError(t, c.apply(t, tc.change), sdk.Conflict, false, "proxy them or delete them at Cloudflare first")
			if len(c.batches) > 0 {
				t.Errorf("sent %+v", c.batches)
			}
		})
	}
}

func TestAnAAAAThatJoinsAProxiedAIsProxied(t *testing.T) {
	c := newCloud(testZone)
	c.put(fakeRecord{Name: "www.example.com", Type: "A", Content: "192.0.2.1", Proxied: true})
	c.put(fakeRecord{Name: "www.example.com", Type: "TXT", Content: `"x"`, TTL: 60})
	for _, change := range []*adiv1.Change{create(set("www", "AAAA", 300, "2001:db8::1")), remove(set("www", "A", 300, "192.0.2.1"))} {
		if err := c.apply(t, change); err != nil {
			t.Fatal(err)
		}
	}
	if left := c.get("www.example.com", "AAAA"); len(left) != 1 || !left[0].Proxied {
		t.Errorf("the zone holds %+v", left)
	}
	wantSet(t, c.listed(t, "www.example.com", "TXT"), set("www", "TXT", 60, "x"))
}

func TestReplacingAMixedSetKeepsItsProxiedRecord(t *testing.T) {
	c := newCloud(testZone)
	c.put(fakeRecord{Name: "www.example.com", Type: "A", Content: "192.0.2.1"})
	c.put(fakeRecord{Name: "www.example.com", Type: "A", Content: "192.0.2.2", Proxied: true})
	if err := c.apply(t, update(set("www", "A", 300, "192.0.2.1", "192.0.2.2"), set("www", "A", 300, "192.0.2.3"))); err != nil {
		t.Fatal(err)
	}
	if left := c.get("www.example.com", "A"); len(left) != 1 || !left[0].Proxied || left[0].Content != "192.0.2.3" {
		t.Errorf("the zone holds %+v", left)
	}
}

func TestAnIncompleteListChangesNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		path   string
		answer func(*cloud) *http.Response
		code   sdk.Code
	}{
		"no records":         {"/dns_records", func(*cloud) *http.Response { return accept(nil, 1) }, sdk.Internal},
		"fewer than counted": {"/dns_records", func(*cloud) *http.Response { return accept([]any{}, 1) }, sdk.Unavailable},
		"no count": {"/dns_records", func(*cloud) *http.Response {
			return answer(http.StatusOK, map[string]any{"success": true, "result": []any{}})
		}, sdk.Internal},
		"another zone": {"/zones", func(c *cloud) *http.Response { return accept([]zone{{ID: c.zones[0].id, Name: testZone}}, 2) }, sdk.Unavailable},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCloud(testZone)
			c.put(fakeRecord{Name: "www.example.com", Type: "A", Content: "192.0.2.1"})
			c.refuse = func(r *http.Request) *http.Response {
				if strings.HasSuffix(r.URL.Path, tc.path) {
					return tc.answer(c)
				}
				return nil
			}
			wantError(t, c.apply(t, create(set("www", "A", 300, "192.0.2.2"))), tc.code, tc.code == sdk.Unavailable, "")
			if len(c.batches) > 0 {
				t.Errorf("sent %+v", c.batches)
			}
		})
	}
}

func TestATextThatIsNotWholeStringsMatchesNoChange(t *testing.T) {
	for _, content := range []string{`"safe"other`, `"safe`, `safe"`, `"safe\`, `"safe\999"`, `"safe\1"`} {
		c := newCloud(testZone)
		c.put(fakeRecord{Name: "a.example.com", Type: "TXT", Content: content})
		wantSet(t, c.listed(t, "a.example.com", "TXT"), set("a", "TXT", 300))
		wantError(t, c.apply(t, remove(set("a", "TXT", 300, "safe"))), sdk.Conflict, false, "can't express")
	}
}

func TestAnUnreadableAnswerToABatchIsTriedAgain(t *testing.T) {
	for _, body := range []string{`{"success":`, `{}`, `<html>`} {
		c := newCloud(testZone)
		c.refuse = func(r *http.Request) *http.Response {
			if r.Method == http.MethodPost {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}
			}
			return nil
		}
		wantError(t, c.apply(t, create(set("a", "A", 300, "192.0.2.1"))), sdk.Unavailable, true, "")
	}
}

func TestARateLimitKeepsItsDelayWithoutItsBody(t *testing.T) {
	c := newCloud(testZone)
	c.refuse = func(*http.Request) *http.Response {
		return &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{"Retry-After": {"240"}}, Body: io.NopCloser(iotest.ErrReader(io.ErrUnexpectedEOF))}
	}
	wantError(t, c.apply(t, create(set("a", "A", 300, "192.0.2.1"))), sdk.Unavailable, true, "240 seconds")
}

func TestTheAutomaticTTLIsListedAsItsSeconds(t *testing.T) {
	c := newCloud(testZone)
	c.put(fakeRecord{Name: "a.example.com", Type: "TXT", Content: `"x"`, TTL: auto})
	wantSet(t, c.listed(t, "a.example.com", "TXT"), set("a", "TXT", 300, "x"))
	if err := c.apply(t, create(set("a", "TXT", 300, "x"))); err != nil || len(c.batches) > 0 {
		t.Errorf("creating what is there gives %v, and sends %v", err, c.batches)
	}
}

func TestATTLCloudflareLacksIsRefused(t *testing.T) {
	c := newCloud(testZone)
	wantError(t, c.apply(t, create(set("a", "A", 1, "192.0.2.1"))), sdk.InvalidArgument, false, "no TTL of 1 second")
	wantError(t, c.apply(t, create(set("a", "A", 20, "192.0.2.1"))), sdk.InvalidArgument, false, "between 60 and 86400")
}

func TestALockedRecordIsListedWithoutValuesAndNeverChanged(t *testing.T) {
	c := newCloud(testZone)
	priority := uint16(10)
	locked := c.put(fakeRecord{Name: "mail.example.com", Type: "MX", Content: "route1.mx.cloudflare.net", Priority: &priority, Meta: map[string]bool{"read_only": true}})
	held := set("mail", "MX", 300, "10 route1.mx.cloudflare.net")
	wantSet(t, c.listed(t, "mail.example.com", "MX"), set("mail", "MX", 300))
	for name, change := range map[string]*adiv1.Change{
		"create": create(held), "update": update(held, set("mail", "MX", 300, "10 mx.example.net")), "delete": remove(held),
	} {
		t.Run(name, func(t *testing.T) { wantError(t, c.apply(t, change), sdk.Conflict, false, "Email Routing") })
	}
	if len(c.batches) > 0 {
		t.Errorf("sent %+v", c.batches)
	}

	t.Run("a lock the list does not show", func(t *testing.T) {
		c.refuse = func(r *http.Request) *http.Response {
			if r.Method == http.MethodGet {
				locked.Meta = nil
				return nil
			}
			locked.Meta = map[string]bool{"read_only": true}
			return nil
		}
		wantError(t, c.apply(t, remove(held)), sdk.Conflict, false, "locks the record")
		if len(c.get("mail.example.com", "MX")) != 1 {
			t.Error("the record is gone")
		}
	})
}

func TestAFullZoneIsNamed(t *testing.T) {
	c := newCloud(testZone)
	for i := range quota {
		c.put(fakeRecord{Name: fmt.Sprintf("h%d.example.com", i), Type: "A", Content: "192.0.2.1"})
	}
	err := c.apply(t, create(set("one-more", "A", 300, "192.0.2.1")))
	wantError(t, err, sdk.Internal, false, "200 on a Free zone")
	if err := c.apply(t, remove(set("h0", "A", 300, "192.0.2.1")), create(set("one-more", "A", 300, "192.0.2.1"))); err != nil {
		t.Errorf("a batch that makes room first: %v", err)
	}
}

func TestEveryPageIsRead(t *testing.T) {
	c := newCloud(testZone)
	c.page = 2
	for i := range 5 {
		c.put(fakeRecord{Name: "a.example.com", Type: "A", Content: fmt.Sprintf("192.0.2.%d", i)})
	}
	if got := c.listed(t, "a.example.com", "A"); len(got.GetValues()) != 5 {
		t.Errorf("got %v, want 5 values", got)
	}
}

func TestZones(t *testing.T) {
	c := newCloud(testZone, testZone)
	wantError(t, c.apply(t, create(set("a", "A", 300, "192.0.2.1"))), sdk.Conflict, false, "2 zones")
	wantError(t, newCloud().apply(t, create(set("a", "A", 300, "192.0.2.1"))), sdk.NotFound, false, "Zone Read")
}

func TestValuesAsCloudflareWritesThem(t *testing.T) {
	c := newCloud(testZone)
	for name, tc := range map[string]struct {
		held fakeRecord
		want []string
	}{
		"bare":    {fakeRecord{Type: "TXT", Content: `v=spf1 -all`}, []string{"v=spf1 -all"}},
		"strings": {fakeRecord{Type: "TXT", Content: `"one " "two\"\\" "\195\188"`}, []string{`one two"\ü`}},
		"bytes":   {fakeRecord{Type: "TXT", Content: `"\255"`}, nil},
		"case":    {fakeRecord{Type: "CNAME", Content: "Target.Example.NET."}, []string{"target.example.net"}},
		"caa":     {fakeRecord{Type: "CAA", Content: "x", Data: []byte(`{"flags":0,"tag":"issue","value":"ca.example.net"}`)}, []string{`0 issue "ca.example.net"`}},
		"srv":     {fakeRecord{Type: "SRV", Content: "x", Data: []byte(`{"priority":1,"weight":2,"port":3,"target":"h.example.net"}`)}, []string{"1 2 3 h.example.net"}},
		"no-data": {fakeRecord{Type: "SRV", Content: "2 3 h.example.net"}, []string{"2 3 h.example.net"}},
		"other":   {fakeRecord{Type: "HTTPS", Content: `1 . alpn="h3"`}, []string{`1 . alpn="h3"`}},
	} {
		tc.held.Name = name + ".example.com"
		c.put(tc.held)
		t.Run(name, func(t *testing.T) {
			wantSet(t, c.listed(t, tc.held.Name, tc.held.Type), set(name, tc.held.Type, 300, tc.want...))
		})
	}
}

func TestAnotherTypeIsUnsupported(t *testing.T) {
	wantError(t, newCloud(testZone).apply(t, create(set("a", "HTTPS", 300, "1 ."))), sdk.Unsupported, false, "HTTPS")
}

func TestARaceIsAConflictToTryAgain(t *testing.T) {
	from, to := set("a", "A", 300, "192.0.2.1"), set("a", "A", 300, "192.0.2.2")
	for name, tc := range map[string]struct {
		change    *adiv1.Change
		meanwhile func(*cloud)
	}{
		"the record is deleted": {update(from, to), func(c *cloud) { c.zones[0].records = nil }},
		"another set is made":   {create(set("b", "A", 300, "192.0.2.1")), func(c *cloud) { c.put(fakeRecord{Name: "b.example.com", Type: "CNAME", Content: "x.example.net"}) }},
		"another TTL is made":   {create(set("c", "A", 60, "192.0.2.1")), func(c *cloud) { c.put(fakeRecord{Name: "c.example.com", Type: "A", Content: "192.0.2.1"}) }},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCloud(testZone)
			c.put(fakeRecord{Name: "a.example.com", Type: "A", Content: "192.0.2.1"})
			c.beforeBatch = func() { tc.meanwhile(c) }
			err := c.apply(t, tc.change)
			wantError(t, err, sdk.Conflict, name != "another set is made", "")
		})
	}
	t.Run("the same set is made", func(t *testing.T) {
		c := newCloud(testZone)
		c.beforeBatch = func() { c.put(fakeRecord{Name: "a.example.com", Type: "A", Content: "192.0.2.1"}) }
		if err := c.apply(t, create(from)); err != nil {
			t.Error(err)
		}
	})
}

func TestABatchWhoseAnswerIsLostGoesAgain(t *testing.T) {
	c := newCloud(testZone)
	c.loseAnswers = 1
	made := create(set("a", "A", 300, "192.0.2.1", "192.0.2.2"))
	wantError(t, c.apply(t, made), sdk.Unavailable, true, "Bad Gateway")
	if err := c.apply(t, made); err != nil || len(c.batches) != 1 {
		t.Errorf("the second try gives %v, after %d batches", err, len(c.batches))
	}
}

// transport answers the driver's calls.
type transport func(*http.Request) (*http.Response, error)

func (answer transport) RoundTrip(r *http.Request) (*http.Response, error) { return answer(r) }

func TestACallWithNoWholeAnswerIsTriedAgain(t *testing.T) {
	for name, answer := range map[string]transport{
		"no connection": func(*http.Request) (*http.Response, error) { return nil, io.ErrUnexpectedEOF },
		"an answer cut short": func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(io.MultiReader(strings.NewReader(`{"success":`), iotest.ErrReader(io.ErrUnexpectedEOF)))}, nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := adiv1.NewDriverClient(client.InProcess(driver("test", answer)))
			_, err := d.RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: account(goodToken), Zone: testZone})
			wantError(t, err, sdk.Unavailable, true, "finding the zone example.com")
		})
	}
}

func TestRefusals(t *testing.T) {
	limited := refuseWith(http.StatusTooManyRequests, 971, "Please wait and consider throttling your request speed")
	limited.Header.Set("Retry-After", "240")
	for name, tc := range map[string]struct {
		response  *http.Response
		code      sdk.Code
		retryable bool
		text      string
	}{
		"an unknown token":     {refuseWith(403, 9109, "Invalid access token"), sdk.Unauthenticated, false, "Invalid access token (9109)"},
		"a malformed token":    {refuseWith(400, 6003, "Invalid request headers"), sdk.Unauthenticated, false, "(6003)"},
		"an expired token":     {refuseWith(401, 10001, "Unable to authenticate request"), sdk.Unauthenticated, false, ""},
		"a missing right":      {refuseWith(403, 9109, "Unauthorized to access requested resource"), sdk.PermissionDenied, false, "DNS Edit"},
		"too many calls":       {limited, sdk.Unavailable, true, "240 seconds"},
		"an outage":            {refuseWith(503, 10000, "down"), sdk.Unavailable, true, "down"},
		"a page of no one":     {&http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("<html>"))}, sdk.Internal, false, "not Cloudflare's"},
		"a failure with a 200": {refuseWith(200, 1234, "odd"), sdk.Internal, false, "odd (1234)"},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCloud(testZone)
			c.refuse = func(*http.Request) *http.Response { return tc.response }
			wantError(t, c.apply(t, create(set("a", "A", 300, "192.0.2.1"))), tc.code, tc.retryable, tc.text)
		})
	}
	t.Run("a token that only reads", func(t *testing.T) {
		c := newCloud(testZone)
		c.readOnly = true
		wantError(t, c.apply(t, create(set("a", "A", 300, "192.0.2.1"))), sdk.PermissionDenied, false, "DNS Edit")
	})
}
