// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package sdk

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/protobuf/proto"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
)

// stub is a provider that gives fixed sets.
type stub struct {
	Unimplemented
	sets []*adiv1.RecordSet
	err  error
}

func (s *stub) Records(context.Context, string) ([]*adiv1.RecordSet, error) { return s.sets, s.err }

func (s *stub) Apply(context.Context, string, []*adiv1.Change) error { return s.err }

func stubDriver(provider Provider, opened *int) Driver {
	return Driver{
		Name:         "stub",
		Capabilities: func(map[string]any) ([]string, error) { return nil, nil },
		Open: func(context.Context, map[string]any, map[string]string) (Provider, error) {
			*opened++
			return provider, nil
		},
	}
}

func TestAServingDriverOpensAnAccountOnce(t *testing.T) {
	opened := 0
	s := NewServer(stubDriver(&stub{}, &opened))
	list := func(token string) {
		t.Helper()
		p := &adiv1.Provider{Credentials: map[string]string{"token": token, "other": "x"}}
		if _, err := s.RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: p, Zone: "example.com"}); err != nil {
			t.Fatal(err)
		}
	}
	list("old")
	list("old")
	if opened != 1 {
		t.Errorf("opened %d times for one account, want 1", opened)
	}
	list("new")
	if opened != 2 {
		t.Errorf("opened %d times after the credentials changed, want 2", opened)
	}
}

func TestADriverWithoutADescriptionSpeaksNoADI12(t *testing.T) {
	s := NewServer(stubDriver(&stub{}, new(int)))
	version, err := s.Version(t.Context(), &adiv1.VersionRequest{})
	if err != nil || !slices.Equal(version.GetProtocols(), []string{"1.0", "1.1"}) {
		t.Errorf("version: got %v, %v, want the protocols 1.0 and 1.1", version, err)
	}
	if _, err := s.Describe(t.Context(), &adiv1.DescribeRequest{}); AsError(err) == nil || AsError(err).Code != Unsupported {
		t.Errorf("describe: got %v, want unsupported", err)
	}
}

func TestAnAccountThatOpensSlowlyHoldsNoOtherUp(t *testing.T) {
	opening, release := make(chan struct{}), make(chan struct{})
	driver := stubDriver(nil, new(int))
	driver.Open = func(_ context.Context, _ map[string]any, credentials map[string]string) (Provider, error) {
		if credentials["token"] == "slow" {
			close(opening)
			<-release
		}
		return &stub{}, nil
	}
	s := NewServer(driver)
	list := func(token string) <-chan error {
		answer := make(chan error, 1)
		go func() {
			p := &adiv1.Provider{Credentials: map[string]string{"token": token}}
			_, err := s.RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: p, Zone: "example.com"})
			answer <- err
		}()
		return answer
	}
	slow := list("slow")
	<-opening
	select {
	case err := <-list("quick"):
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("the other account waits for the slow one")
	}
	close(release)
	if err := <-slow; err != nil {
		t.Error(err)
	}
}

// slow is a provider that answers only once its call is stopped.
type slow struct{ stub }

func (slow) Records(ctx context.Context, _ string) ([]*adiv1.RecordSet, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestAnOperationEndsAtItsTimeLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		opened, start := 0, time.Now()
		_, err := NewServer(stubDriver(&slow{}, &opened)).RecordsList(t.Context(), &adiv1.RecordsListRequest{Zone: "example.com"})
		if failure := AsError(err); failure == nil || failure.Code != Unavailable || !failure.Retryable || time.Since(start) != time.Minute {
			t.Errorf("got %v after %s, want a retryable unavailable after a minute", err, time.Since(start))
		}
	})
}

func TestRecordsListGivesTheSchemasForm(t *testing.T) {
	provider := &stub{sets: []*adiv1.RecordSet{
		{Name: "WWW.Example.com.", Type: "cname", Ttl: 60, Values: []string{"Target.Example.NET."}},
		{Name: "example.com", Type: "NS", Values: []string{"ns1.example.net."}},
		{Name: "example.com.", Type: "SOA", Values: []string{"whatever"}},
		{Name: "child.example.com", Type: "NS", Ttl: 5, Values: []string{"b.example.net.", "a.example.net."}},
		{Name: "alias.example.com", Type: "A", Ttl: 5},
		{Name: "odd.example.com", Type: "A", Ttl: 5, Values: []string{"not an address"}},
	}}
	opened := 0
	got, err := NewServer(stubDriver(provider, &opened)).RecordsList(t.Context(), &adiv1.RecordsListRequest{Zone: "Example.com."})
	if err != nil {
		t.Fatal(err)
	}
	want := &adiv1.RecordsListResponse{Records: []*adiv1.RecordSet{
		{Name: "alias.example.com", Type: "A", Ttl: 5},
		{Name: "child.example.com", Type: "NS", Ttl: 5, Values: []string{"a.example.net", "b.example.net"}},
		{Name: "odd.example.com", Type: "A", Ttl: 5, Values: []string{"not an address"}},
		{Name: "www.example.com", Type: "CNAME", Ttl: 60, Values: []string{"target.example.net"}},
	}}
	if !proto.Equal(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestAProvidersOwnErrorIsInternal(t *testing.T) {
	opened := 0
	_, err := NewServer(stubDriver(&stub{err: errors.New("boom")}, &opened)).RecordsList(t.Context(), &adiv1.RecordsListRequest{Zone: "example.com"})
	var failure *Error
	if !errors.As(err, &failure) || *failure != (Error{Code: Internal, Message: "boom"}) {
		t.Errorf("got %#v, want the internal error boom", err)
	}
}

func TestNoChangeMatchesASetWithNoValues(t *testing.T) {
	alias := &adiv1.RecordSet{Name: "a.example.com", Type: "A", Ttl: 300}
	set := &adiv1.RecordSet{Name: "a.example.com", Type: "A", Ttl: 300, Values: []string{"192.0.2.1"}}
	for name, change := range map[string]*adiv1.Change{
		"create": {Change: &adiv1.Change_Create{Create: set}},
		"update": {Change: &adiv1.Change_Update_{Update: &adiv1.Change_Update{From: set, To: set}}},
		"delete": {Change: &adiv1.Change_Delete{Delete: set}},
	} {
		step, err := Decide(alias, change)
		if AsError(err) == nil || AsError(err).Code != Conflict || !strings.Contains(err.Error(), "such as an alias") {
			t.Errorf("%s: got %v, %v, want a conflict that names an alias", name, step, err)
		}
	}
}

func TestCanonicalValueRefuses(t *testing.T) {
	for kind, values := range map[string][]string{
		"A":     {"", "192.0.2", "2001:db8::1", "example.com"},
		"AAAA":  {"192.0.2.1", "::ffff:g", "fe80::1%eth0"},
		"CNAME": {"", "a b", "a..b", strings.Repeat("a", 64) + ".example.com"},
		"MX":    {"mail.example.com", "x mail.example.com", "70000 mail.example.com", "10 a b"},
		"SRV":   {"1 2 host.example.com", "1 2 3 4 host.example.com"},
		"CAA":   {`0 issue`, `256 issue "x"`, `0 issue "a"b"`},
	} {
		for _, value := range values {
			if got, err := canonicalValue(kind, value); err == nil {
				t.Errorf("%s %q is taken as %q", kind, value, got)
			}
		}
	}
}

func TestCanonicalValueGivesOneForm(t *testing.T) {
	for _, tc := range []struct{ kind, value, want string }{
		{"AAAA", "2001:DB8:0::1", "2001:db8::1"},
		{"MX", "010  Mail.Example.com.", "10 mail.example.com"},
		{"MX", "0 .", "0 ."},
		{"SRV", "0 5 443 Host.example.com.", "0 5 443 host.example.com"},
		{"CAA", "0 ISSUE ca.example.com", `0 issue "ca.example.com"`},
		{"TXT", "  Kept As Is ", "  Kept As Is "},
		{"TLSA", "3 1  1 abcd", "3 1 1 abcd"},
	} {
		if got, err := canonicalValue(tc.kind, tc.value); err != nil || got != tc.want {
			t.Errorf("%s %q: got %q, %v, want %q", tc.kind, tc.value, got, err, tc.want)
		}
	}
}

func TestDecodeRefusesAnUnknownKey(t *testing.T) {
	var into struct {
		Known string `json:"known"`
	}
	err := Decode(map[string]any{"knwon": "x"}, &into)
	if AsError(err) == nil || AsError(err).Code != InvalidArgument || !strings.Contains(err.Error(), "knwon") {
		t.Errorf("got %v, want an invalid-argument that names the key", err)
	}
}
