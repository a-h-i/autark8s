// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package conformance holds the test every ADI driver must pass, whatever it is written in.
package conformance

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

// Setup is the driver under test, and what the test may use at its provider.
type Setup struct {
	// Driver reaches the driver: client.Exec, client.Dial or client.InProcess.
	Driver   grpc.ClientConnInterface
	Provider *adiv1.Provider
	// Zone exists. The test writes and deletes sets named adi-conformance*, and a TXT set at the apex.
	Zone string
	// NewZone does not exist. With the capability zones, the test makes and deletes it.
	NewZone string
	// Principal has no right on Zone. With the capability writer-grants, the test grants and revokes one.
	Principal string
	// ForeignPrincipal holds the same grant on Zone as the driver makes, from someone else. Empty skips its test.
	ForeignPrincipal string
	// ForeignHeld says whether ForeignPrincipal still has that right.
	ForeignHeld func() bool
}

// Run tests the driver's operations, each as a caller sees it.
func Run(t *testing.T, setup Setup) {
	s := suite{Setup: setup, Client: adiv1.NewDriverClient(patient{timed{setup.Driver, t}, t})}
	declared := s.capabilities(t)
	t.Run("version", s.version)
	t.Run("describe", func(t *testing.T) { Describe(t, setup.Driver, setup.Provider) })
	t.Run("records", func(t *testing.T) {
		t.Run("every type keeps its values", s.recordTypes)
		t.Run("a set's life", s.recordLife)
		t.Run("a change that expects something else conflicts", s.recordConflicts)
		t.Run("a batch leaves other sets alone", s.recordsUntouched)
		t.Run("a batch replaces a type by another", s.typeSwap)
		t.Run("a set the zone can't hold is a failure", s.impossibleSet)
		t.Run("the largest batch fits in the time limit", s.largestBatch)
		t.Run("the provider's own sets stay out", s.apexSets)
		t.Run("an invalid request is refused", s.invalidRecords)
		t.Run("a missing zone is not found", s.missingZone)
	})
	groups := []struct {
		capability string
		works      func(*testing.T)
		operations map[string]func(context.Context) error
	}{
		{sdk.Zones, s.zones, map[string]func(context.Context) error{
			"zone-get": func(ctx context.Context) error {
				_, err := s.Client.ZoneGet(ctx, &adiv1.ZoneGetRequest{Provider: s.Provider, Zone: s.Zone})
				return err
			},
			"zone-ensure": func(ctx context.Context) error {
				_, err := s.Client.ZoneEnsure(ctx, &adiv1.ZoneEnsureRequest{Provider: s.Provider, Zone: s.Zone})
				return err
			},
			"zone-delete": func(ctx context.Context) error {
				_, err := s.Client.ZoneDelete(ctx, &adiv1.ZoneDeleteRequest{Provider: s.Provider, Zone: "adi-conformance-missing." + s.Zone})
				return err
			},
		}},
		{sdk.WriterGrants, s.grants, map[string]func(context.Context) error{
			"writer-grant-list": func(ctx context.Context) error {
				_, err := s.Client.WriterGrantList(ctx, &adiv1.WriterGrantListRequest{Provider: s.Provider, Zone: s.Zone})
				return err
			},
			"writer-grant":  s.grant(s.Principal),
			"writer-revoke": s.revoke(s.Principal),
		}},
		{sdk.Writers, nil, map[string]func(context.Context) error{
			"writer-list": func(ctx context.Context) error {
				_, err := s.Client.WriterList(ctx, &adiv1.WriterListRequest{Provider: s.Provider, NamePrefix: "adi-conformance"})
				return err
			},
			"writer-ensure": func(ctx context.Context) error {
				_, err := s.Client.WriterEnsure(ctx, &adiv1.WriterEnsureRequest{Provider: s.Provider, Name: "adi-conformance"})
				return err
			},
			"writer-delete": func(ctx context.Context) error {
				_, err := s.Client.WriterDelete(ctx, &adiv1.WriterDeleteRequest{Provider: s.Provider, Name: "adi-conformance"})
				return err
			},
		}},
	}
	for _, group := range groups {
		switch {
		case !slices.Contains(declared, group.capability):
			t.Run("without "+group.capability, func(t *testing.T) {
				for name, operation := range group.operations {
					t.Run(name+" is unsupported", func(t *testing.T) { wantCode(t, operation(t.Context()), sdk.Unsupported) })
				}
			})
		case group.works == nil:
			t.Errorf("the driver declares %s, which this test does not cover", group.capability)
		default:
			t.Run(group.capability, group.works)
		}
	}
	if slices.Contains(declared, sdk.AtomicBatch) {
		t.Run("a failed batch changes nothing", s.atomicBatch)
	}
}

type suite struct {
	Setup
	Client adiv1.DriverClient
}

// resendFor is how long after a call's start it may be sent again. One try may take a minute, and a provider that counts
// requests by the minute may refuse for another.
const resendFor = 3 * time.Minute

// patient sends a call again after a retryable unavailable, as the schema has callers do.
type patient struct {
	grpc.ClientConnInterface
	t *testing.T
}

func (c patient) Invoke(ctx context.Context, method string, request, reply any, options ...grpc.CallOption) error {
	start, pause := time.Now(), time.Second
	for {
		err := c.ClientConnInterface.Invoke(ctx, method, request, reply, options...)
		failure := sdk.AsError(err)
		if failure == nil || failure.Code != sdk.Unavailable || !failure.Retryable || time.Since(start)+pause > resendFor {
			return err
		}
		c.t.Logf("%s goes again in %s: %v", sdk.Operation(path.Base(method)), pause, err)
		select {
		case <-ctx.Done():
			return err
		case <-time.After(pause):
		}
		pause = min(2*pause, 10*time.Second)
	}
}

// timed fails the test for a call that takes longer than the protocol allows.
type timed struct {
	grpc.ClientConnInterface
	t *testing.T
}

func (c timed) Invoke(ctx context.Context, method string, request, reply any, options ...grpc.CallOption) error {
	operation, start := sdk.Operation(path.Base(method)), time.Now()
	err := c.ClientConnInterface.Invoke(ctx, method, request, reply, options...)
	if took, limit := time.Since(start), sdk.TimeLimit(operation); took > limit {
		c.t.Errorf("%s took %s, and may take %s", operation, took.Round(time.Millisecond), limit)
	}
	return err
}

func (s suite) capabilities(t *testing.T) []string {
	t.Helper()
	response, err := s.Client.Capabilities(t.Context(), &adiv1.CapabilitiesRequest{Provider: &adiv1.Provider{Settings: s.Provider.GetSettings()}})
	if err != nil {
		t.Fatalf("capabilities: %v", err)
	}
	known := []string{sdk.Zones, sdk.Writers, sdk.WriterGrants, sdk.AtomicBatch}
	for _, capability := range response.GetCapabilities() {
		if !slices.Contains(known, capability) {
			t.Errorf("capabilities: %q is not one of %q", capability, known)
		}
	}
	return response.GetCapabilities()
}

func (s suite) version(t *testing.T) {
	response, err := s.Client.Version(t.Context(), &adiv1.VersionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if response.GetDriver() == "" || !slices.Contains(response.GetTransports(), "exec") {
		t.Errorf("got %v, want a driver's name and the transport exec", response)
	}
	for _, protocol := range []string{sdk.Protocol, "1.1", sdk.LatestProtocol} {
		if !slices.Contains(response.GetProtocols(), protocol) {
			t.Errorf("the driver speaks %q, want %s too", response.GetProtocols(), protocol)
		}
	}
}

// set is a set the test may write, under a name of its own.
func (s suite) set(label, kind string, ttl uint32, values ...string) *adiv1.RecordSet {
	return &adiv1.RecordSet{Name: "adi-conformance" + label + "." + s.Zone, Type: kind, Ttl: ttl, Values: values}
}

func (s suite) recordTypes(t *testing.T) {
	apex := s.set("", "TXT", 300, "adi-conformance")
	apex.Name = s.Zone
	wildcard := s.set("", "A", 300, "192.0.2.9")
	wildcard.Name = "*." + wildcard.Name
	for name, set := range map[string]*adiv1.RecordSet{
		"A":            s.set("-a", "A", 60, "192.0.2.1", "192.0.2.2"),
		"AAAA":         s.set("-aaaa", "AAAA", 300, "2001:db8::1"),
		"CAA":          s.set("-caa", "CAA", 300, `0 issue "ca.example.com"`, `128 issuewild ";"`),
		"CNAME":        s.set("-cname", "CNAME", 300, "target.example.com"),
		"MX":           s.set("-mx", "MX", 300, "10 mail.example.com"),
		"NS":           s.set("-ns", "NS", 300, "ns1.example.com", "ns2.example.com"),
		"PTR":          s.set("-ptr", "PTR", 300, "host.example.com"),
		"SRV":          s.set("-srv", "SRV", 300, "1 2 443 host.example.com"),
		"TXT":          s.set("-txt", "TXT", 300, `heritage=x,y="z" \ ;`, "second"),
		"a long TXT":   s.set("-long", "TXT", 300, strings.Repeat("0123456789", 60)),
		"the apex":     apex,
		"a wildcard":   wildcard,
		"a service":    {Name: "_acme-challenge.adi-conformance." + s.Zone, Type: "TXT", Ttl: 60, Values: []string{"token"}},
		"a given form": s.set("-form", "CNAME", 300, "target.example.com"),
	} {
		t.Run(name, func(t *testing.T) {
			given := proto.CloneOf(set)
			if name == "a given form" {
				given = &adiv1.RecordSet{Name: strings.ToUpper(set.GetName()) + ".", Type: "cname", Values: []string{"Target.Example.COM."}}
			}
			s.make(t, given)
			s.wantListed(t, set)
		})
	}
}

func (s suite) recordLife(t *testing.T) {
	first, second := s.set("-life", "A", 60, "192.0.2.1"), s.set("-life", "A", 120, "192.0.2.2", "192.0.2.3")
	slower := s.set("-life", "A", 600, "192.0.2.2", "192.0.2.3")
	s.cleanUp(t, first)
	for _, step := range []struct {
		name   string
		change *adiv1.Change
		want   *adiv1.RecordSet
	}{
		{"create", create(first), first},
		{"update", update(first, second), second},
		{"update of the TTL alone", update(second, slower), slower},
		{"delete", remove(slower), nil},
	} {
		for _, again := range []string{"", ", again"} {
			if err := s.apply(t.Context(), step.change); err != nil {
				t.Fatalf("%s%s: %v", step.name, again, err)
			}
			if got := s.find(t, first); !proto.Equal(got, step.want) {
				t.Fatalf("%s%s: the zone holds %v, want %v", step.name, again, got, step.want)
			}
		}
	}
}

func (s suite) recordConflicts(t *testing.T) {
	existing, other, stale := s.set("-conflict", "A", 60, "192.0.2.1"), s.set("-conflict", "A", 60, "192.0.2.2"), s.set("-conflict", "A", 60, "192.0.2.3")
	missing := s.set("-conflict-missing", "A", 60, "192.0.2.1")
	s.make(t, existing)
	for name, change := range map[string]*adiv1.Change{
		"create over another":     create(other),
		"update from another":     update(stale, other),
		"delete of another":       remove(stale),
		"update of a missing set": update(missing, s.set("-conflict-missing", "A", 60, "192.0.2.2")),
	} {
		t.Run(name, func(t *testing.T) {
			wantCode(t, s.apply(t.Context(), change), sdk.Conflict)
			s.wantListed(t, existing)
			if got := s.find(t, missing); got != nil {
				t.Errorf("the zone holds %v, which nothing created", got)
			}
		})
	}
}

func (s suite) recordsUntouched(t *testing.T) {
	bystander, sibling := s.set("-bystander", "TXT", 60, "bystander"), s.set("-batch", "TXT", 60, "sibling")
	old, changed := s.set("-old", "A", 60, "192.0.2.1"), s.set("-changed", "A", 60, "192.0.2.1")
	after, added := s.set("-changed", "A", 60, "192.0.2.7"), s.set("-batch", "A", 60, "192.0.2.1")
	s.make(t, bystander, sibling, old, changed)
	s.cleanUp(t, added)
	if err := s.apply(t.Context(), create(added), update(changed, after), remove(old)); err != nil {
		t.Fatal(err)
	}
	s.wantListed(t, bystander, sibling, after, added)
	if got := s.find(t, old); got != nil {
		t.Errorf("the zone still holds %v", got)
	}
}

func (s suite) typeSwap(t *testing.T) {
	address, alias := s.set("-swap", "A", 60, "192.0.2.1"), s.set("-swap", "CNAME", 60, "target.example.com")
	s.make(t, address)
	s.cleanUp(t, alias)
	if err := s.apply(t.Context(), create(alias), remove(address)); err != nil {
		t.Fatal(err)
	}
	s.wantListed(t, alias)
	if got := s.find(t, address); got != nil {
		t.Errorf("the zone still holds %v", got)
	}
}

func (s suite) largestBatch(t *testing.T) {
	var creates, deletes []*adiv1.Change
	for i := range sdk.MaxChanges {
		set := s.set(fmt.Sprintf("-many-%d", i), "A", 60, "192.0.2.1")
		creates, deletes = append(creates, create(set)), append(deletes, remove(set))
	}
	t.Cleanup(func() { _ = s.apply(context.WithoutCancel(t.Context()), deletes...) })
	before := len(s.list(t, s.Zone))
	for _, batch := range []struct {
		name    string
		changes []*adiv1.Change
		want    int
	}{{"creating", creates, before + sdk.MaxChanges}, {"deleting", deletes, before}} {
		if err := s.apply(t.Context(), batch.changes...); err != nil {
			t.Fatalf("%s %d sets: %v", batch.name, sdk.MaxChanges, err)
		}
		if got := len(s.list(t, s.Zone)); got != batch.want {
			t.Fatalf("after %s %d sets the zone holds %d, want %d", batch.name, sdk.MaxChanges, got, batch.want)
		}
	}
	extra := create(s.set("-many-more", "A", 60, "192.0.2.1"))
	wantCode(t, s.apply(t.Context(), append(creates, extra)...), sdk.InvalidArgument)
}

// A CNAME can't share its name. RFC 2136 servers accept the update and ignore it.
func (s suite) impossibleSet(t *testing.T) {
	address, alias := s.set("-impossible", "A", 60, "192.0.2.1"), s.set("-impossible", "CNAME", 60, "target.example.com")
	s.make(t, address)
	s.cleanUp(t, alias)
	if err := s.apply(t.Context(), create(alias)); err == nil {
		t.Error("creating a CNAME beside an A set succeeds")
	}
	s.wantListed(t, address)
}

func (s suite) apexSets(t *testing.T) {
	for _, set := range s.list(t, s.Zone) {
		if set.GetType() == "SOA" || (set.GetType() == "NS" && set.GetName() == s.Zone) {
			t.Errorf("records-list gives %v, which is the provider's", set)
		}
	}
	wantCode(t, s.apply(t.Context(), create(&adiv1.RecordSet{Name: s.Zone, Type: "NS", Values: []string{"ns.example.com"}})), sdk.InvalidArgument)
}

func (s suite) invalidRecords(t *testing.T) {
	outside := s.set("", "A", 60, "192.0.2.1")
	outside.Name = "adi-conformance.outside.invalid"
	star := s.set("", "TXT", 60, "owner")
	star.Name = "a-owner.*." + star.Name
	for name, changes := range map[string][]*adiv1.Change{
		"a name outside the zone": {create(outside)},
		"a star inside a name":    {create(star)},
		"a value of another type": {create(s.set("", "A", 60, "2001:db8::1"))},
		"no values":               {create(s.set("", "A", 60))},
		"an empty change":         {{}},
		"one set twice":           {create(s.set("", "A", 60, "192.0.2.1")), remove(s.set("", "A", 60, "192.0.2.2"))},
		"an update that renames":  {update(s.set("", "A", 60, "192.0.2.1"), s.set("-other", "A", 60, "192.0.2.1"))},
	} {
		t.Run(name, func(t *testing.T) { wantCode(t, s.apply(t.Context(), changes...), sdk.InvalidArgument) })
	}
}

func (s suite) missingZone(t *testing.T) {
	zone := "adi-conformance-missing." + s.Zone
	_, err := s.Client.RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: s.Provider, Zone: zone})
	wantCode(t, err, sdk.NotFound)
	set := &adiv1.RecordSet{Name: "a." + zone, Type: "A", Values: []string{"192.0.2.1"}}
	_, err = s.Client.RecordsApply(t.Context(), &adiv1.RecordsApplyRequest{Provider: s.Provider, Zone: zone, Changes: []*adiv1.Change{create(set)}})
	wantCode(t, err, sdk.NotFound)
}

func (s suite) atomicBatch(t *testing.T) {
	existing, added := s.set("-atomic", "A", 60, "192.0.2.1"), s.set("-atomic-added", "A", 60, "192.0.2.1")
	s.make(t, existing)
	s.cleanUp(t, added)
	wantCode(t, s.apply(t.Context(), create(added), create(s.set("-atomic", "A", 60, "192.0.2.2"))), sdk.Conflict)
	if got := s.find(t, added); got != nil {
		t.Errorf("the failed batch made %v", got)
	}
}

func (s suite) zones(t *testing.T) {
	get := func() (*adiv1.Zone, error) {
		response, err := s.Client.ZoneGet(t.Context(), &adiv1.ZoneGetRequest{Provider: s.Provider, Zone: s.NewZone})
		return response.GetZone(), err
	}
	remove := func(ctx context.Context) error {
		_, err := s.Client.ZoneDelete(ctx, &adiv1.ZoneDeleteRequest{Provider: s.Provider, Zone: s.NewZone})
		return err
	}
	_, err := get()
	wantCode(t, err, sdk.NotFound)
	t.Cleanup(func() { _ = remove(context.WithoutCancel(t.Context())) })
	var made *adiv1.Zone
	for _, created := range []bool{true, false} {
		response, err := s.Client.ZoneEnsure(t.Context(), &adiv1.ZoneEnsureRequest{Provider: s.Provider, Zone: s.NewZone})
		if err != nil {
			t.Fatalf("zone-ensure: %v", err)
		}
		if response.GetCreated() != created || response.GetZone().GetName() != s.NewZone || len(response.GetZone().GetNameServers()) == 0 {
			t.Fatalf("zone-ensure: got %v, want %s with name servers and created %t", response, s.NewZone, created)
		}
		if made == nil {
			made = response.GetZone()
			set := &adiv1.RecordSet{Name: "adi-conformance." + s.NewZone, Type: "TXT", Ttl: 60, Values: []string{"kept"}}
			if _, err := s.Client.RecordsApply(t.Context(), &adiv1.RecordsApplyRequest{Provider: s.Provider, Zone: s.NewZone, Changes: []*adiv1.Change{create(set)}}); err != nil {
				t.Fatalf("records-apply in the new zone: %v", err)
			}
		}
	}
	if got, err := get(); err != nil || !proto.Equal(got, made) {
		t.Errorf("zone-get: got %v, %v, want %v", got, err, made)
	}
	if got := s.list(t, s.NewZone); len(got) != 1 {
		t.Errorf("after a second zone-ensure the zone holds %v, want the one set made in it", got)
	}
	for _, again := range []string{"", ", again"} {
		if err := remove(t.Context()); err != nil {
			t.Errorf("zone-delete%s: %v", again, err)
		}
	}
	_, err = get()
	wantCode(t, err, sdk.NotFound)
}

func (s suite) grant(principal string) func(context.Context) error {
	return func(ctx context.Context) error {
		_, err := s.Client.WriterGrant(ctx, &adiv1.WriterGrantRequest{Provider: s.Provider, Zone: s.Zone, Principal: principal})
		return err
	}
}

func (s suite) revoke(principal string) func(context.Context) error {
	return func(ctx context.Context) error {
		_, err := s.Client.WriterRevoke(ctx, &adiv1.WriterRevokeRequest{Provider: s.Provider, Zone: s.Zone, Principal: principal})
		return err
	}
}

func (s suite) granted(t *testing.T, principal string) int {
	t.Helper()
	response, err := s.Client.WriterGrantList(t.Context(), &adiv1.WriterGrantListRequest{Provider: s.Provider, Zone: s.Zone})
	if err != nil {
		t.Fatalf("writer-grant-list: %v", err)
	}
	held := 0
	for _, grant := range response.GetGrants() {
		if grant.GetPrincipal() == principal {
			if grant.GetForeign() != (principal == s.ForeignPrincipal) {
				t.Errorf("wrong ownership for %s: foreign=%t", principal, grant.GetForeign())
			}
			held++
		}
	}
	return held
}

func (s suite) grants(t *testing.T) {
	t.Run("a grant's life", func(t *testing.T) {
		t.Cleanup(func() { _ = s.revoke(s.Principal)(context.WithoutCancel(t.Context())) })
		for _, step := range []struct {
			name string
			run  func(context.Context) error
			want int
		}{
			{"writer-grant", s.grant(s.Principal), 1},
			{"writer-revoke", s.revoke(s.Principal), 0},
		} {
			for _, again := range []string{"", ", again"} {
				if err := step.run(t.Context()); err != nil {
					t.Fatalf("%s%s: %v", step.name, again, err)
				}
				if got := s.granted(t, s.Principal); got != step.want {
					t.Fatalf("%s%s: the list has the principal %d times, want %d", step.name, again, got, step.want)
				}
			}
		}
	})
	t.Run("a grant in a missing zone is not found", func(t *testing.T) {
		_, err := s.Client.WriterGrant(t.Context(), &adiv1.WriterGrantRequest{Provider: s.Provider, Zone: "adi-conformance-missing." + s.Zone, Principal: s.Principal})
		wantCode(t, err, sdk.NotFound)
	})
	t.Run("a grant the driver did not make is left alone", func(t *testing.T) {
		if s.ForeignPrincipal == "" {
			t.Skip("the setup has no ForeignPrincipal")
		}
		if err := s.grant(s.ForeignPrincipal)(t.Context()); err != nil {
			t.Errorf("writer-grant: %v", err)
		}
		if got := s.granted(t, s.ForeignPrincipal); got != 1 {
			t.Error("writer-grant-list must include the foreign grant once")
		}
		if err := s.revoke(s.ForeignPrincipal)(t.Context()); err != nil {
			t.Errorf("writer-revoke: %v", err)
		}
		if !s.ForeignHeld() || s.granted(t, s.ForeignPrincipal) != 1 {
			t.Error("the principal lost its right")
		}
	})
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

func (s suite) apply(ctx context.Context, changes ...*adiv1.Change) error {
	_, err := s.Client.RecordsApply(ctx, &adiv1.RecordsApplyRequest{Provider: s.Provider, Zone: s.Zone, Changes: changes})
	return err
}

// make creates sets for the length of a test.
func (s suite) make(t *testing.T, sets ...*adiv1.RecordSet) {
	t.Helper()
	for _, set := range sets {
		s.cleanUp(t, set)
		if err := s.apply(t.Context(), create(set)); err != nil {
			t.Fatalf("creating %v: %v", set, err)
		}
	}
}

// cleanUp deletes whatever the zone holds under a set's name and type when the test ends.
func (s suite) cleanUp(t *testing.T, set *adiv1.RecordSet) {
	t.Cleanup(func() {
		ctx := context.WithoutCancel(t.Context())
		response, err := s.Client.RecordsList(ctx, &adiv1.RecordsListRequest{Provider: s.Provider, Zone: s.Zone})
		if err != nil {
			t.Errorf("cleaning up %s: %v", set.GetName(), err)
			return
		}
		if left := in(response.GetRecords(), set); left != nil {
			if err := s.apply(ctx, remove(left)); err != nil {
				t.Errorf("cleaning up %s: %v", set.GetName(), err)
			}
		}
	})
}

func (s suite) list(t *testing.T, zone string) []*adiv1.RecordSet {
	t.Helper()
	response, err := s.Client.RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: s.Provider, Zone: zone})
	if err != nil {
		t.Fatalf("records-list: %v", err)
	}
	return response.GetRecords()
}

// in gives the set with the name and type of another, its values sorted, or nil.
func in(sets []*adiv1.RecordSet, like *adiv1.RecordSet) *adiv1.RecordSet {
	name := strings.ToLower(strings.TrimSuffix(like.GetName(), "."))
	for _, set := range sets {
		if set.GetName() == name && strings.EqualFold(set.GetType(), like.GetType()) {
			found := proto.CloneOf(set)
			slices.Sort(found.Values)
			return found
		}
	}
	return nil
}

func (s suite) find(t *testing.T, like *adiv1.RecordSet) *adiv1.RecordSet {
	t.Helper()
	return in(s.list(t, s.Zone), like)
}

func (s suite) wantListed(t *testing.T, sets ...*adiv1.RecordSet) {
	t.Helper()
	listed := s.list(t, s.Zone)
	for _, want := range sets {
		want = proto.CloneOf(want)
		slices.Sort(want.Values)
		if got := in(listed, want); !proto.Equal(got, want) {
			t.Errorf("the zone holds %v, want %v", got, want)
		}
	}
}

func wantCode(t *testing.T, err error, want sdk.Code) {
	t.Helper()
	var failure *sdk.Error
	if !errors.As(err, &failure) || failure.Code != want {
		t.Errorf("got the error %v, want the code %s", err, want)
	}
}
