// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/adi/sdk/client"
	"github.com/a-h-i/autark8s/adi/sdk/conformance"
)

const testZone = "example.com"

func account(token string) *adiv1.Provider {
	return &adiv1.Provider{Credentials: map[string]string{"api_token": token}}
}

func TestConformance(t *testing.T) {
	conn := client.InProcess(driver("test", newCloud()))
	conformance.Run(t, conformance.Setup{Driver: conn, Provider: account("fixture"), Zone: testZone})
	conformance.Omissions(t, conn, account("fixture"))
	ownershipNames(t, conn, account("fixture"), testZone)
}

func update(from, to *adiv1.RecordSet) *adiv1.Change {
	return &adiv1.Change{Change: &adiv1.Change_Update_{Update: &adiv1.Change_Update{From: from, To: to}}}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func reply(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}

func wantFailure(t *testing.T, err error, code sdk.Code, part string) {
	t.Helper()
	if err == nil || sdk.AsError(err).Code != code || !strings.Contains(err.Error(), part) || strings.Contains(err.Error(), "fixture") {
		t.Fatalf("got %v, want %s containing %q without credentials", err, code, part)
	}
}

func TestRefusals(t *testing.T) {
	for _, tc := range []struct {
		status int
		reason string
		code   sdk.Code
		part   string
	}{
		{401, "unauthorized", sdk.Unauthenticated, "token"},
		{403, "maintenance", sdk.Unavailable, "maintenance"},
		{403, "resource_limit_exceeded", sdk.Internal, "quota"},
		{422, "service_error", sdk.Unavailable, "service_error"},
		{403, "forbidden", sdk.PermissionDenied, "Read & Write"},
		{409, "conflict", sdk.Unavailable, "temporarily"},
		{422, "invalid_input", sdk.InvalidArgument, "422"},
		{423, "protected", sdk.Conflict, "lift protection"},
		{423, "locked", sdk.Unavailable, "temporarily"},
		{429, "rate_limit_exceeded", sdk.Unavailable, "17"},
		{503, "unavailable", sdk.Unavailable, "temporarily"},
		{302, "", sdk.Internal, "302"},
	} {
		calls := 0
		tr := transport(func(*http.Request) (*http.Response, error) {
			calls++
			r := reply(tc.status, `{"error":{"code":"`+tc.reason+`","message":"fixture"}}`)
			r.Header.Set("Retry-After", "17")
			return r, nil
		})
		_, err := open(t, driver("test", tr), "fixture").Records(t.Context(), testZone)
		wantFailure(t, err, tc.code, tc.part)
		if calls != 1 {
			t.Errorf("status %d took %d calls", tc.status, calls)
		}
	}
}

func TestReplay(t *testing.T) {
	for _, lost := range []string{"change_ttl", "set_records"} {
		t.Run(lost, func(t *testing.T) {
			c := newCloud()
			k := key{"test", "A"}
			c.put(rrset{Name: k.name, Type: k.kind, Records: []record{{Value: "192.0.2.1"}}})
			var writes []string
			tr := transport(func(req *http.Request) (*http.Response, error) {
				resp, err := c.RoundTrip(req)
				if req.Method == "POST" {
					parts := strings.Split(req.URL.Path, "/")
					op := parts[len(parts)-1]
					writes = append(writes, op)
					if op == lost {
						resp.Body.Close()
						return nil, io.ErrUnexpectedEOF
					}
				}
				return resp, err
			})
			p := open(t, driver("test", tr), "fixture")
			old := &adiv1.RecordSet{Name: "test.example.com", Type: "A", Values: []string{"192.0.2.1"}, Ttl: 3600}
			next := &adiv1.RecordSet{Name: old.Name, Type: "A", Values: []string{"192.0.2.2"}, Ttl: 300}
			apply := func() error { return p.Apply(t.Context(), testZone, []*adiv1.Change{update(old, next)}) }
			wantFailure(t, apply(), sdk.Unavailable, "did not answer")
			if err := apply(); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(writes, []string{"change_ttl", "set_records"}) || c.sets[k].Records[0].Value != next.Values[0] || *c.sets[k].TTL != 300 {
				t.Fatalf("after %v got %+v", writes, c.sets[k])
			}
		})
	}
}

func TestActions(t *testing.T) {
	for _, tc := range []struct {
		body string
		code sdk.Code
		part string
	}{
		{`{"actions":[{"id":42,"status":"success"}]}`, "", ""},
		{`{"actions":[{"id":42,"status":"error","error":{"code":"protected"}}]}`, sdk.Conflict, "protection"},
		{`{"actions":[{"id":42,"status":"error","error":{"code":"locked"}}]}`, sdk.Unavailable, "locked"},
		{`{"actions":[{"id":42,"status":"error","error":{"code":"action_failed"}}]}`, sdk.Internal, "action_failed"},
		{`{"actions":[{"id":42,"status":"error","error":{"code":"service_error"}}]}`, sdk.Unavailable, "service_error"},
		{`{"actions":[{"id":43,"status":"success"}]}`, sdk.Unavailable, "mismatched"},
		{`{"actions":[{"id":42,"status":"unknown"}]}`, sdk.Unavailable, "unknown"},
		{`{`, sdk.Unavailable, "incomplete"},
	} {
		tr := transport(func(req *http.Request) (*http.Response, error) {
			if req.Method == "POST" {
				return reply(201, `{"action":{"id":42,"status":"running"}}`), nil
			}
			if req.URL.RequestURI() != "/v1/zones/actions?id=42" {
				t.Fatalf("wrong poll %s", req.URL.Path)
			}
			return reply(200, tc.body), nil
		})
		err := open(t, driver("test", tr), "fixture").api.change(t.Context(), mutation{"POST", "/7/rrsets", nil})
		if tc.code != "" {
			wantFailure(t, err, tc.code, tc.part)
		} else if err != nil {
			t.Fatal(err)
		}
	}
}

func TestIncompleteList(t *testing.T) {
	for old, bad := range map[string]string{
		`"next_page":null`: `"next_page":2`,
		`"last_page":1`:    `"last_page":2`,
		`"page":1`:         `"page":2`,
		`"per_page":50`:    `"per_page":0`,
		`"next_page":`:     `"missing":`,
	} {
		c := newCloud()
		tr := transport(func(req *http.Request) (*http.Response, error) {
			if req.Method != "GET" {
				t.Fatal("wrote from incomplete page")
			}
			r, err := c.RoundTrip(req)
			if strings.HasSuffix(req.URL.Path, "/rrsets") {
				data, _ := io.ReadAll(r.Body)
				r.Body.Close()
				r.Body = io.NopCloser(strings.NewReader(strings.Replace(string(data), old, bad, 1)))
			}
			return r, err
		})
		target := &adiv1.RecordSet{Name: "a.example.com", Type: "A", Ttl: 60, Values: []string{"192.0.2.1"}}
		err := open(t, driver("test", tr), "fixture").Apply(t.Context(), testZone, []*adiv1.Change{{Change: &adiv1.Change_Create{Create: target}}})
		wantFailure(t, err, sdk.Unavailable, "page")
	}
}

func TestProtected(t *testing.T) {
	c := newCloud()
	r := rrset{Name: "protected", Type: "A", Records: []record{{Value: "192.0.2.1"}}}
	r.Protection.Change = new(true)
	c.put(r)
	p := open(t, driver("test", c), "fixture")
	target := &adiv1.RecordSet{Name: "protected.example.com", Type: "A", Ttl: 3600, Values: []string{"192.0.2.1"}}
	err := p.Apply(t.Context(), testZone, []*adiv1.Change{{Change: &adiv1.Change_Delete{Delete: target}}})
	wantFailure(t, err, sdk.Conflict, "lift change protection")
	c.mode = "secondary"
	_, err = p.Records(t.Context(), testZone)
	wantFailure(t, err, sdk.Unsupported, "primary")
}

func TestTexts(t *testing.T) {
	for raw, want := range map[string]string{`"a\032" "b"`: "a b", `"\195\169"`: "é", `"\034"`: `"`, `""`: ""} {
		if got, ok := valueOf(testZone, "TXT", raw); !ok || got != want {
			t.Errorf("%q became %q", raw, got)
		}
	}
	for _, raw := range []string{`"unfinished`, `"\256"`, `"\2"`, `"\255"`, `"a"b`} {
		if _, ok := valueOf(testZone, "TXT", raw); ok {
			t.Errorf("accepted %q", raw)
		}
	}
	if got := wire("TXT", strings.Repeat("x", 255)+"é"); got != `"`+strings.Repeat("x", 255)+`" "\195\169"` {
		t.Errorf("long text: %s", got)
	}
}

func TestCredentials(t *testing.T) {
	d := Driver("test")
	for _, tc := range []struct {
		settings    map[string]any
		credentials map[string]string
		want        string
	}{
		{map[string]any{"project": "wrong"}, nil, "project"},
		{nil, map[string]string{"password": "fixture"}, "password"},
		{nil, map[string]string{"api_token": "fixture\n"}, "line break"},
		{nil, nil, "missing"},
	} {
		_, err := d.Open(t.Context(), tc.settings, tc.credentials)
		wantFailure(t, err, sdk.InvalidArgument, tc.want)
	}
}

func TestBadZoneData(t *testing.T) {
	for _, tc := range []struct {
		body string
		part string
	}{
		{`{"zone":{"name":"elsewhere.com","id":7,"ttl":60,"mode":"primary"}}`, "incomplete"},
		{`{"zone":{"name":"example.com","id":7,"ttl":60,"mode":"primary","status":"error"}}`, "publication"},
	} {
		tr := transport(func(*http.Request) (*http.Response, error) { return reply(200, tc.body), nil })
		_, err := open(t, driver("test", tr), "fixture").Records(t.Context(), testZone)
		wantFailure(t, err, sdk.Unavailable, tc.part)
	}
	c := newCloud()
	c.put(rrset{Name: "a", Type: "A"})
	_, err := open(t, driver("test", c), "fixture").Records(t.Context(), testZone)
	wantFailure(t, err, sdk.Unavailable, "incomplete")
	c = newCloud()
	delete(c.sets, key{"@", "NS"})
	_, err = open(t, driver("test", c), "fixture").Records(t.Context(), testZone)
	wantFailure(t, err, sdk.Unavailable, "apex")
}

func TestInvalidWrite(t *testing.T) {
	c := newCloud()
	p := open(t, driver("test", c), "fixture")
	for _, tc := range []struct {
		kind string
		code sdk.Code
		part string
	}{
		{"A", sdk.InvalidArgument, "TTL"}, {"HINFO", sdk.Unsupported, "HINFO"},
	} {
		target := &adiv1.RecordSet{Name: "short.example.com", Type: tc.kind, Ttl: 59, Values: []string{"192.0.2.1"}}
		err := p.Apply(t.Context(), testZone, []*adiv1.Change{{Change: &adiv1.Change_Create{Create: target}}})
		wantFailure(t, err, tc.code, tc.part)
	}
}

func TestRateLimitWithoutDelay(t *testing.T) {
	tr := transport(func(*http.Request) (*http.Response, error) { return reply(429, ""), nil })
	_, err := open(t, driver("test", tr), "fixture").Records(t.Context(), testZone)
	wantFailure(t, err, sdk.Unavailable, "rate limit")
	if strings.Contains(err.Error(), "RateLimit-Reset") {
		t.Errorf("unexpected reset time: %v", err)
	}
}

func TestRateLimitWhilePolling(t *testing.T) {
	tr := transport(func(req *http.Request) (*http.Response, error) {
		if req.Method == "POST" {
			return reply(201, `{"action":{"id":42,"status":"running"}}`), nil
		}
		r := reply(429, "")
		r.Header.Set("RateLimit-Reset", "1888888888")
		return r, nil
	})
	err := open(t, driver("test", tr), "fixture").api.change(t.Context(), mutation{"POST", "/7/rrsets", nil})
	wantFailure(t, err, sdk.Unavailable, "1888888888")
}

func TestSurvivingValues(t *testing.T) {
	for _, tc := range []struct{ kind, raw, canonical, extra string }{
		{"MX", "010  Mail", "10 mail.example.com", "20 backup.example.com"},
		{"SRV", "01  2 0443 WEB.", "1 2 443 web", "2 2 443 backup.example.com"},
		{"CAA", `0 ISSUE "ca.example.com"`, `0 issue "ca.example.com"`, `0 issue "other.example.com"`},
		{"NS", "ns", "ns.example.com", "backup.example.com"},
		{"PTR", "@", "example.com", "backup.example.com"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			c := newCloud()
			keep := record{tc.raw, "keep"}
			c.put(rrset{Name: "host", Type: tc.kind, Records: []record{keep}})
			writes := 0
			tr := transport(func(req *http.Request) (*http.Response, error) {
				if strings.HasSuffix(req.URL.Path, "/set_records") {
					writes++
				}
				return c.RoundTrip(req)
			})
			d := adiv1.NewDriverClient(client.InProcess(driver("test", tr)))
			set := func(ttl uint32, values ...string) *adiv1.RecordSet {
				return &adiv1.RecordSet{Name: "host.example.com", Type: tc.kind, Ttl: ttl, Values: values}
			}
			from := set(3600, tc.canonical)
			for i, to := range []*adiv1.RecordSet{set(120, tc.canonical), set(120, tc.canonical, tc.extra)} {
				_, err := d.RecordsApply(t.Context(), &adiv1.RecordsApplyRequest{Provider: account("fixture"), Zone: testZone, Changes: []*adiv1.Change{update(from, to)}})
				if err != nil {
					t.Fatal(err)
				}
				r := c.sets[key{"host", tc.kind}]
				if writes != i || *r.TTL != 120 || len(r.Records) != i+1 || !slices.Contains(r.Records, keep) {
					t.Fatalf("after %d replacements got %+v", writes, r)
				}
				from = to
			}
		})
	}
}

func TestAmbiguousValues(t *testing.T) {
	c := newCloud()
	c.put(rrset{Name: "ambiguous", Type: "MX", Records: []record{{Value: "10 mail"}, {Value: "10 mail.example.com."}}})
	c.put(rrset{Name: "other", Type: "MX", Records: []record{{Value: "0 ."}}})
	d := adiv1.NewDriverClient(client.InProcess(driver("test", c)))
	r, err := d.RecordsList(t.Context(), &adiv1.RecordsListRequest{Zone: testZone, Provider: account("fixture")})
	if err != nil {
		t.Fatal(err)
	}
	sets := r.GetRecords()
	if len(sets) != 2 || sets[0].Name != "ambiguous.example.com" || len(sets[0].Values) != 0 || !slices.Equal(sets[1].Values, []string{"0 ."}) {
		t.Fatalf("listed %v", sets)
	}
}

func TestCreateRace(t *testing.T) {
	for _, tc := range []struct {
		ttl     uint32
		value   string
		matches bool
	}{
		{300, "192.0.2.1", true}, {60, "192.0.2.1", false}, {300, "192.0.2.9", false},
	} {
		c := newCloud()
		tr := transport(func(req *http.Request) (*http.Response, error) {
			if req.Method == "POST" {
				c.put(rrset{Name: "race", Type: "A", TTL: &tc.ttl, Records: []record{{Value: tc.value}}})
				return reply(409, `{"error":{"code":"conflict"}}`), nil
			}
			return c.RoundTrip(req)
		})
		target := &adiv1.RecordSet{Name: "race.example.com", Type: "A", Ttl: 300, Values: []string{"192.0.2.1"}}
		err := open(t, driver("test", tr), "fixture").Apply(t.Context(), testZone, []*adiv1.Change{{Change: &adiv1.Change_Create{Create: target}}})
		if !tc.matches {
			wantFailure(t, err, sdk.Conflict, "conflict")
		} else if err != nil {
			t.Fatal(err)
		}
	}
}

func TestRelativeHostTargets(t *testing.T) {
	c := newCloud()
	c.put(rrset{Name: "www", Type: "CNAME", Records: []record{{Value: "web", Comment: "site"}}})
	c.put(rrset{Name: "apexalias", Type: "CNAME", Records: []record{{Value: "@"}}})
	c.put(rrset{Name: "@", Type: "MX", Records: []record{{Value: "10 mail", Comment: "mail"}}})

	conn := client.InProcess(driver("test", c))
	d := adiv1.NewDriverClient(conn)
	resp, err := d.RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: account("fixture"), Zone: testZone})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, s := range resp.GetRecords() {
		got[s.GetType()+" "+s.GetName()] = s.GetValues()
	}
	if v := got["CNAME www.example.com"]; len(v) != 1 || v[0] != "web.example.com" {
		t.Errorf("relative CNAME misread: got %q, want [\"web.example.com\"]", v)
	}
	if v := got["CNAME apexalias.example.com"]; len(v) != 1 || v[0] != "example.com" {
		t.Errorf("apex CNAME @ misread: got %q, want [\"example.com\"]", v)
	}
	if v := got["MX example.com"]; len(v) != 1 || v[0] != "10 mail.example.com" {
		t.Errorf("relative MX misread: got %q, want [\"10 mail.example.com\"]", v)
	}
	del := &adiv1.Change{Change: &adiv1.Change_Delete{Delete: &adiv1.RecordSet{
		Name: "apexalias.example.com", Type: "CNAME", Ttl: 3600, Values: got["CNAME apexalias.example.com"],
	}}}
	if _, err := d.RecordsApply(t.Context(), &adiv1.RecordsApplyRequest{Provider: account("fixture"), Zone: testZone, Changes: []*adiv1.Change{del}}); err != nil {
		t.Errorf("deleting CNAME @ using listed value failed: %v", err)
	}
}

func TestVisibleBeforePublished(t *testing.T) {
	c := newCloud()
	c.status = "updating"
	p := open(t, driver("test", c), "fixture")
	set := &adiv1.RecordSet{Name: "seen.example.com", Type: "A", Ttl: 60, Values: []string{"192.0.2.1"}}
	batch := []*adiv1.Change{{Change: &adiv1.Change_Create{Create: set}}}
	if err := p.Apply(t.Context(), testZone, batch); err != nil {
		t.Fatal(err)
	}
	wantFailure(t, p.Apply(t.Context(), testZone, batch), sdk.Unavailable, "publishing")
	c.status = "ok"
	if err := p.Apply(t.Context(), testZone, batch); err != nil {
		t.Fatal(err)
	}
}

func TestIndependentChanges(t *testing.T) {
	c := newCloud()
	posts := 0
	tr := transport(func(req *http.Request) (*http.Response, error) {
		if req.Method == "POST" {
			posts++
			return reply(201, fmt.Sprintf(`{"action":{"id":%d,"status":"running"}}`, posts)), nil
		}
		if req.URL.Path == "/v1/zones/actions" {
			ids := req.URL.Query()["id"]
			slices.Sort(ids)
			if posts != 2 || !slices.Equal(ids, []string{"1", "2"}) {
				t.Fatalf("polled %v after %d writes", ids, posts)
			}
			return reply(200, `{"actions":[{"id":2,"status":"success"},{"id":1,"status":"error","error":{"code":"service_error"}}]}`), nil
		}
		return c.RoundTrip(req)
	})
	var changes []*adiv1.Change
	for _, label := range []string{"one", "two"} {
		set := &adiv1.RecordSet{Name: label + ".example.com", Type: "A", Ttl: 60, Values: []string{"192.0.2.1"}}
		changes = append(changes, &adiv1.Change{Change: &adiv1.Change_Create{Create: set}})
	}
	err := open(t, driver("test", tr), "fixture").Apply(t.Context(), testZone, changes)
	wantFailure(t, err, sdk.Unavailable, "service_error")
}

func TestRetryFailedCreate(t *testing.T) {
	c := newCloud()
	failed := false
	tr := transport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/v1/zones/7/actions" && failed {
			return reply(200, `{"actions":[{"id":43,"status":"error","error":{"code":"service_error"}}]}`), nil
		}
		if _, madeA := c.sets[key{"a", "A"}]; req.Method == "POST" && !failed && madeA {
			failed = true
			return reply(201, `{"action":{"id":43,"status":"error","error":{"code":"service_error"}}}`), nil
		}
		return c.RoundTrip(req)
	})
	p := open(t, driver("test", tr), "fixture")
	var batch []*adiv1.Change
	for _, label := range []string{"a", "b"} {
		set := &adiv1.RecordSet{Name: label + "." + testZone, Type: "A", Ttl: 60, Values: []string{"192.0.2.1"}}
		batch = append(batch, &adiv1.Change{Change: &adiv1.Change_Create{Create: set}})
	}
	wantFailure(t, p.Apply(t.Context(), testZone, batch), sdk.Unavailable, "service_error")
	if err := p.Apply(t.Context(), testZone, batch); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"a", "b"} {
		if !slices.Equal(c.sets[key{label, "A"}].Records, []record{{Value: "192.0.2.1"}}) {
			t.Errorf("missing %s after retry", label)
		}
	}
}
