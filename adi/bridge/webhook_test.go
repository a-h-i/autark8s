// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package bridge

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func ask(t *testing.T, p *provider, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	Webhook(p).ServeHTTP(recorder, httptest.NewRequest(method, path, strings.NewReader(body)))
	return recorder
}

func wantStatus(t *testing.T, got *httptest.ResponseRecorder, status int, says string) {
	t.Helper()
	if got.Code != status || !strings.Contains(got.Body.String(), says) {
		t.Fatalf("got %d %q, want %d with %q", got.Code, got.Body, status, says)
	}
}

func wantJSON(t *testing.T, got *httptest.ResponseRecorder, want string) {
	t.Helper()
	wantStatus(t, got, http.StatusOK, "")
	if kind := got.Header().Get("Content-Type"); kind != webhookMediaType {
		t.Errorf("the content type is %q", kind)
	}
	var a, b any
	if err := json.Unmarshal(got.Body.Bytes(), &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("got  %s\nwant %s", got.Body, want)
	}
}

func TestNegotiationNamesTheZones(t *testing.T) {
	wantJSON(t, ask(t, newAccount().provider("main", zone, other), "GET", "/", ""), `{"include":["example.com","example.org"]}`)
}

func TestRecordsOfEveryZone(t *testing.T) {
	a := newAccount()
	a.put(zone, "www.example.com", "A", "192.0.2.1", "192.0.2.2")
	a.put(zone, "alias.example.com", "A")
	a.put(other, "example.org", "TXT", "some text")
	wantJSON(t, ask(t, a.provider("main", zone, other), "GET", "/records", ""), `[
		{"dnsName":"alias.example.com","recordType":"A","recordTTL":300},
		{"dnsName":"www.example.com","recordType":"A","recordTTL":300,"targets":["192.0.2.1","192.0.2.2"]},
		{"dnsName":"example.org","recordType":"TXT","recordTTL":300,"targets":["some text"]}]`)
}

func TestChanges(t *testing.T) {
	a := newAccount()
	a.put(zone, "old.example.com", "A", "192.0.2.1")
	a.put(zone, "gone.example.com", "CNAME", "www.example.com")
	p := a.provider("main", zone, other)
	wantStatus(t, ask(t, p, "POST", "/records", `{
		"create":[{"dnsName":"new.example.org","recordType":"A","targets":["192.0.2.9"],"recordTTL":60},
			{"dnsName":"_a-owner.new.example.org","recordType":"TXT","targets":["\"heritage=external-dns,external-dns/owner=ci-main\""],"labels":{"ownedRecord":"new.example.org"}}],
		"updateOld":[{"dnsName":"old.example.com","recordType":"A","targets":["192.0.2.1"]}],
		"updateNew":[{"dnsName":"old.example.com","recordType":"A","targets":["192.0.2.2"]}],
		"delete":[{"dnsName":"gone.example.com","recordType":"CNAME","targets":["www.example.com"]}]}`), http.StatusNoContent, "")
	wantHeld(t, a, zone, "old.example.com A 192.0.2.2")
	wantHeld(t, a, other, "new.example.org A 192.0.2.9", "_a-owner.new.example.org TXT heritage=external-dns,external-dns/owner=ci-main")
}

// creates is a POST body that makes an A record and its ownership record for each name.
func creates(names ...string) string {
	var endpoints []endpoint
	for _, name := range names {
		endpoints = append(endpoints,
			endpoint{DNSName: name, RecordType: "A", Targets: []string{"192.0.2.1"}},
			endpoint{DNSName: "_a-owner." + name, RecordType: "TXT", Targets: []string{`"owned"`}, Labels: map[string]string{"ownedRecord": name}})
	}
	body, _ := json.Marshal(endpointChanges{Create: endpoints})
	return string(body)
}

func hosts(count int) []string {
	var names []string
	for i := range count {
		names = append(names, fmt.Sprintf("host-%d.example.com", i))
	}
	return names
}

func TestARefusedRecordStopsOnlyItsOwnOwnershipRecord(t *testing.T) {
	a := newAccount()
	a.refused = "bad.example.com"
	wantStatus(t, ask(t, a.provider("main", zone), "POST", "/records", creates("one.example.com", "bad.example.com", "two.example.com")),
		http.StatusInternalServerError, "bad.example.com is refused")
	wantHeld(t, a, zone, "one.example.com A 192.0.2.1", "_a-owner.one.example.com TXT owned",
		"two.example.com A 192.0.2.1", "_a-owner.two.example.com TXT owned")
}

func TestAProviderThatIsDownIsAskedOnce(t *testing.T) {
	a := newAccount()
	a.down = true
	p := a.provider("main", zone)
	// Two batches' worth.
	wantStatus(t, ask(t, p, "POST", "/records", creates(hosts(60)...)), http.StatusInternalServerError, "the provider is down")
	if _, applies := a.calls(); applies != 1 {
		t.Errorf("the driver was called %d times", applies)
	}
	wantStatus(t, ask(t, p, "GET", "/records", ""), http.StatusInternalServerError, "the provider is down")
}

func TestMoreChangesThanABatchTakes(t *testing.T) {
	a := newAccount()
	wantStatus(t, ask(t, a.provider("main", zone), "POST", "/records", creates(hosts(120)...)), http.StatusNoContent, "")
	if held := len(a.holds(zone)); held != 240 {
		t.Errorf("the zone holds %d sets, not 240", held)
	}
}

func TestChangesTheBridgeCannotPlace(t *testing.T) {
	a := newAccount()
	p := a.provider("main", zone)
	wantStatus(t, ask(t, p, "POST", "/records", creates("www.example.net", "www.example.com")),
		http.StatusInternalServerError, "www.example.net is in none of the zones of main")
	wantHeld(t, a, zone, "www.example.com A 192.0.2.1", "_a-owner.www.example.com TXT owned")
	wantStatus(t, ask(t, p, "POST", "/records", `{"updateNew":[{"dnsName":"www.example.com","recordType":"A","targets":["192.0.2.2"]}]}`),
		http.StatusInternalServerError, "does not say what it replaces")
	wantStatus(t, ask(t, p, "POST", "/records", `nonsense`), http.StatusInternalServerError, "invalid character")
}

func TestAdjustedEndpointsCompareEqualToListedOnes(t *testing.T) {
	a := newAccount()
	wantJSON(t, ask(t, a.provider("main", zone), "POST", "/adjustendpoints", `[
		{"dnsName":"a.example.com","recordType":"AAAA","targets":["2001:DB8:0::1"],"recordTTL":60,"labels":{"resource":"x"},"providerSpecific":[{"name":"alias","value":"true"}]},
		{"dnsName":"b.example.com","recordType":"CNAME","targets":["WWW.example.com."]},
		{"dnsName":"c.example.com","recordType":"MX","targets":["10 mail.example.com.","0 ."]},
		{"dnsName":"d.example.com","recordType":"TXT","targets":["\"a \\\"b\\\" \" \"c\"","plain \"text\""]},
		{"dnsName":"e.example.com","recordType":"A","targets":["192.0.2.1"],"setIdentifier":"eu"}]`), `[
		{"dnsName":"a.example.com","recordType":"AAAA","targets":["2001:db8::1"],"recordTTL":60,"labels":{"resource":"x"}},
		{"dnsName":"b.example.com","recordType":"CNAME","targets":["www.example.com"]},
		{"dnsName":"c.example.com","recordType":"MX","targets":["10 mail.example.com","0 ."]},
		{"dnsName":"d.example.com","recordType":"TXT","targets":["a \"b\" c","plain \"text\""]}]`)
}

func TestARecordOfARoutingPolicyIsLoggedOnceWhileItStays(t *testing.T) {
	webhook := Webhook(newAccount().provider("main", zone))
	sync := func(sets ...string) func() {
		endpoints := []endpoint{}
		for _, set := range sets {
			endpoints = append(endpoints, endpoint{DNSName: "www.example.com", RecordType: "A", Targets: []string{"192.0.2.1"}, SetIdentifier: set})
		}
		body, _ := json.Marshal(endpoints)
		return func() {
			recorder := httptest.NewRecorder()
			webhook.ServeHTTP(recorder, httptest.NewRequest("POST", "/adjustendpoints", strings.NewReader(string(body))))
			wantJSON(t, recorder, "[]")
		}
	}
	for _, step := range []struct {
		does string
		sync func()
		want int
	}{
		{"the first sync", sync("eu"), 1},
		{"the same again", sync("eu"), 0},
		{"another beside it", sync("eu", "us"), 1},
		{"both gone", sync(), 0},
		{"both back", sync("eu", "us"), 2},
	} {
		if got := strings.Count(logged(step.sync), "record left out"); got != step.want {
			t.Errorf("%s: %d lines in the log, not %d", step.does, got, step.want)
		}
	}
}
