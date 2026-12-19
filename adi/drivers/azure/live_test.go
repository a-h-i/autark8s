// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package azure

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/to"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/authorization/armauthorization/v2"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/dns/armdns"
	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/structpb"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/adi/sdk/client"
	"github.com/a-h-i/autark8s/adi/sdk/conformance"
)

// TestLive runs the conformance test on a throwaway zone at Azure, logs what each operation takes, and compares
// Azure's errors with the fakes'. It runs only with ADI_AZURE_LIVE=1, on the account the environment names.
func TestLive(t *testing.T) {
	if os.Getenv("ADI_AZURE_LIVE") != "1" {
		t.Skip("ADI_AZURE_LIVE is not 1")
	}
	live(t, nil, environment(t))
}

// TestSweep deletes what killed live runs left, its own and other modules' alike. It runs only with ADI_AZURE_SWEEP=1.
func TestSweep(t *testing.T) {
	if os.Getenv("ADI_AZURE_SWEEP") != "1" {
		t.Skip("ADI_AZURE_SWEEP is not 1")
	}
	account := environment(t)
	d := driver("sweep", nil)
	sweep(t, openProvider(t, d, account), client.InProcess(d), account)
}

// TestLiveOnTheFakes keeps the live test itself working, and its clean-up with it.
func TestLiveOnTheFakes(t *testing.T) {
	c := newCloud()
	t.Run("live", func(t *testing.T) { live(t, c.transport(), account(t)) })
	if len(c.zones) != 0 || len(c.assignments) != 0 {
		t.Errorf("%d zones and %d role assignments are left", len(c.zones), len(c.assignments))
	}
}

func TestLiveDeletesWhatAKilledRunLeft(t *testing.T) {
	old, recent := liveZone(time.Now().Add(-2*time.Hour)), liveZone(time.Now().Add(-30*time.Minute))
	c := newCloud(old, "new."+old, "apps."+old, recent, "adi-live-mine.invalid", "x-"+old, zone)
	c.assign(groupID+"/providers/Microsoft.Network/dnszones/"+old, principal, zoneContributor)
	c.assign(groupID+"/providers/Microsoft.Network/dnszones/apps."+old, principal, zoneContributor)
	t.Run("live", func(t *testing.T) { live(t, c.transport(), account(t)) })
	got, want := slices.Sorted(maps.Keys(c.zones)), slices.Sorted(slices.Values([]string{recent, "adi-live-mine.invalid", "x-" + old, zone}))
	if !slices.Equal(got, want) || len(c.assignments) != 0 {
		t.Errorf("got the zones %v and %d role assignments, want %v and none", got, len(c.assignments), want)
	}
}

func TestTheProbeLeavesNoRoleAssignment(t *testing.T) {
	c := newCloud(zone)
	c.duplicates = true
	t.Run("probe", func(t *testing.T) { probe(t, openProvider(t, c.driver(), account(t)), zone, principal) })
	if len(c.assignments) != 0 {
		t.Errorf("%d role assignments are left", len(c.assignments))
	}
}

// environment is the account to test on, with the variables the Azure SDK's own tools read.
func environment(t *testing.T) *adiv1.Provider {
	t.Helper()
	variable := func(name string) string {
		value := os.Getenv(name)
		if value == "" {
			t.Fatalf("%s is not set", name)
		}
		return value
	}
	settings, err := structpb.NewStruct(map[string]any{
		"subscription_id": variable("AZURE_SUBSCRIPTION_ID"), "resource_group": variable("ADI_AZURE_RESOURCE_GROUP"),
	})
	if err != nil {
		t.Fatal(err)
	}
	credentials := map[string]string{"tenant_id": variable("AZURE_TENANT_ID"), "client_id": variable("AZURE_CLIENT_ID")}
	if file := os.Getenv("AZURE_FEDERATED_TOKEN_FILE"); file != "" {
		credentials["federated_token_file"] = file
	} else {
		credentials["client_secret"] = variable("AZURE_CLIENT_SECRET")
	}
	return &adiv1.Provider{Settings: settings, Credentials: credentials}
}

func live(t *testing.T, transport policy.Transporter, account *adiv1.Provider) {
	d := driver("live", transport)
	p := openProvider(t, d, account)
	principal := ownPrincipal(t, transport, account)

	zone := liveZone(time.Now())
	conn := &stopwatch{ClientConnInterface: client.InProcess(d), took: map[string][]time.Duration{}}
	t.Cleanup(func() { conn.report(t) })
	sweep(t, p, conn, account)
	for _, name := range []string{zone, "new." + zone} {
		t.Cleanup(func() { deleteZone(t, conn, account, name) })
	}
	t.Logf("the zone is %s", zone)
	if _, err := adiv1.NewDriverClient(conn).ZoneEnsure(t.Context(), &adiv1.ZoneEnsureRequest{Provider: account, Zone: zone}); err != nil {
		t.Fatal(err)
	}

	t.Run("errors", func(t *testing.T) { compareErrors(t, p, zone, principal) })
	t.Run("the names of ownership records", func(t *testing.T) { ownershipNames(t, conn, account, zone) })
	t.Run("conformance", func(t *testing.T) {
		conformance.Run(t, conformance.Setup{
			Driver: conn, Provider: account, Zone: zone, NewZone: "new." + zone, Principal: principal,
		})
	})
	t.Run("a grant from someone else", func(t *testing.T) { foreignGrant(t, p, conn, account, zone, principal) })
}

const (
	// made is how a zone's name says when it was made, as Azure does not.
	made = "20060102-150405"
	// leftover is longer than a live run takes.
	leftover = time.Hour
)

// liveName matches a live zone and the zones a test makes below it.
var liveName = regexp.MustCompile(`^(?:[a-z0-9-]+\.)?adi-live-(\d{8}-\d{6})-[a-z0-9]+\.invalid$`)

func liveZone(at time.Time) string {
	return fmt.Sprintf("adi-live-%s-%s.invalid", at.UTC().Format(made), strings.ToLower(rand.Text()[:12]))
}

func openProvider(t *testing.T, d sdk.Driver, account *adiv1.Provider) *provider {
	t.Helper()
	opened, err := d.Open(t.Context(), account.GetSettings().AsMap(), account.GetCredentials())
	if err != nil {
		t.Fatal(err)
	}
	return opened.(*provider)
}

// ownPrincipal times a login, and gives the service principal's object id, a claim of the token.
func ownPrincipal(t *testing.T, transport policy.Transporter, account *adiv1.Provider) string {
	t.Helper()
	var c credentials
	if err := sdk.Decode(account.GetCredentials(), &c); err != nil {
		t.Fatal(err)
	}
	credential, err := login(c, policy.ClientOptions{Retry: retries, Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	token, err := credential.GetToken(t.Context(), policy.TokenRequestOptions{Scopes: []string{"https://management.azure.com/.default"}})
	if err != nil {
		t.Fatal(failed(err, "logging in"))
	}
	t.Logf("a login takes %s", time.Since(start).Round(time.Millisecond))
	var claims struct {
		ObjectID string `json:"oid"`
	}
	parts := strings.Split(token.Token, ".")
	if len(parts) == 3 {
		if text, err := base64.RawURLEncoding.DecodeString(parts[1]); err == nil {
			_ = json.Unmarshal(text, &claims)
		}
	}
	if claims.ObjectID == "" {
		t.Fatal("the access token names no object id")
	}
	return claims.ObjectID
}

// sweep deletes the zones that killed runs left, and the role assignments on them.
func sweep(t *testing.T, p *provider, conn grpc.ClientConnInterface, account *adiv1.Provider) {
	t.Helper()
	for pager := p.zones.NewListByResourceGroupPager(p.ResourceGroup, nil); pager.More(); {
		page, err := pager.NextPage(t.Context())
		if err != nil {
			t.Fatal(failed(err, "listing the zones"))
		}
		for _, found := range page.Value {
			name := liveName.FindStringSubmatch(value(found.Name))
			if name == nil {
				continue
			}
			if at, err := time.Parse(made, name[1]); err != nil || time.Since(at) < leftover {
				continue
			}
			t.Logf("deleting %s, which an earlier run left", name[0])
			assignments, err := p.assignments(t.Context(), name[0], value(found.ID))
			if err != nil {
				t.Error(err)
			}
			for _, assignment := range assignments {
				if _, err := p.roles.DeleteByID(t.Context(), strings.TrimPrefix(value(assignment.ID), "/"), nil); err != nil {
					t.Errorf("the role assignment %s is left: %v", value(assignment.ID), err)
				}
			}
			deleteZone(t, conn, account, name[0])
		}
	}
}

// deleteZone works after a failed test too, whose context has ended.
func deleteZone(t *testing.T, conn grpc.ClientConnInterface, account *adiv1.Provider, zone string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	for {
		_, err := adiv1.NewDriverClient(conn).ZoneDelete(ctx, &adiv1.ZoneDeleteRequest{Provider: account, Zone: zone})
		if err == nil {
			return
		}
		if !sdk.AsError(err).Retryable || ctx.Err() != nil {
			t.Errorf("the zone %s is left, delete it by hand: %v", zone, err)
			return
		}
		time.Sleep(time.Second)
	}
}

// stopwatch records what each operation takes.
type stopwatch struct {
	grpc.ClientConnInterface
	mu   sync.Mutex
	took map[string][]time.Duration
}

func (s *stopwatch) Invoke(ctx context.Context, method string, request, reply any, options ...grpc.CallOption) error {
	start := time.Now()
	err := s.ClientConnInterface.Invoke(ctx, method, request, reply, options...)
	s.mu.Lock()
	defer s.mu.Unlock()
	operation := sdk.Operation(path.Base(method))
	s.took[operation] = append(s.took[operation], time.Since(start))
	return err
}

func (s *stopwatch) report(t *testing.T) {
	for _, operation := range slices.Sorted(maps.Keys(s.took)) {
		took := slices.Sorted(slices.Values(s.took[operation]))
		t.Logf("%-18s %4d calls: shortest %s, median %s, longest %s", operation, len(took),
			took[0].Round(time.Millisecond), took[len(took)/2].Round(time.Millisecond), took[len(took)-1].Round(time.Millisecond))
	}
}

// answered is how Azure, or its fake, refuses a call.
type answered struct {
	status int
	azure  string
	code   sdk.Code
}

func answerOf(err error) answered {
	var response *azcore.ResponseError
	if errors.As(err, &response) {
		return answered{response.StatusCode, response.ErrorCode, code(response)}
	}
	if err != nil {
		return answered{azure: err.Error()}
	}
	return answered{}
}

// compareErrors holds the fakes to what Azure answers.
func compareErrors(t *testing.T, p *provider, zone, principal string) {
	fake := probe(t, openProvider(t, newCloud(zone).driver(), account(t)), zone, principal)
	real := probe(t, p, zone, principal)
	for _, name := range slices.Sorted(maps.Keys(real)) {
		got, want := real[name], fake[name]
		t.Logf("%s: Azure answers %d %q, taken as %q", name, got.status, got.azure, got.code)
		// An error code's text counts only where the driver reads it.
		if got.status != want.status || got.code != want.code || (want.azure == "RoleAssignmentExists" && got.azure != want.azure) {
			t.Errorf("%s: Azure answers %+v, and its fake %+v", name, got, want)
		}
	}
}

// probe makes the calls the driver counts on Azure to refuse, in a zone with nothing in it.
func probe(t *testing.T, p *provider, zone, principal string) map[string]answered {
	t.Helper()
	ctx, group, missing := t.Context(), p.ResourceGroup, "missing."+zone
	set := armdns.RecordSet{Properties: &armdns.RecordSetProperties{TTL: to.Ptr[int64](60), ARecords: []*armdns.ARecord{{IPv4Address: to.Ptr("192.0.2.1")}}}}
	alias := armdns.RecordSet{Properties: &armdns.RecordSetProperties{TTL: to.Ptr[int64](60), CnameRecord: &armdns.CnameRecord{Cname: to.Ptr("target.example.com")}}}
	onlyNew := &armdns.RecordSetsClientCreateOrUpdateOptions{IfNoneMatch: to.Ptr("*")}
	stale := to.Ptr("00000000-0000-0000-0000-000000000000")
	if _, err := p.records.CreateOrUpdate(ctx, group, zone, "probe", armdns.RecordTypeA, set, onlyNew); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = p.records.Delete(context.WithoutCancel(ctx), group, zone, "probe", armdns.RecordTypeA, nil)
	})
	answers := map[string]answered{}
	ask := func(name string, err error) { answers[name] = answerOf(err) }

	_, err := p.zones.Get(ctx, group, missing, nil)
	ask("reading a missing zone", err)
	_, err = p.zones.CreateOrUpdate(ctx, group, zone, armdns.Zone{Location: to.Ptr("global")}, &armdns.ZonesClientCreateOrUpdateOptions{IfNoneMatch: to.Ptr("*")})
	ask("making a zone that exists", err)
	_, err = p.records.Get(ctx, group, zone, "missing", armdns.RecordTypeA, nil)
	ask("reading a missing set", err)
	_, err = p.records.Get(ctx, group, missing, "a", armdns.RecordTypeA, nil)
	ask("reading a set in a missing zone", err)
	_, err = p.records.NewListAllByDNSZonePager(group, missing, nil).NextPage(ctx)
	ask("listing a missing zone", err)
	_, err = p.records.CreateOrUpdate(ctx, group, zone, "probe", armdns.RecordTypeA, set, onlyNew)
	ask("making a set that exists", err)
	_, err = p.records.CreateOrUpdate(ctx, group, zone, "probe", armdns.RecordTypeA, set, &armdns.RecordSetsClientCreateOrUpdateOptions{IfMatch: stale})
	ask("updating a set that changed", err)
	_, err = p.records.Delete(ctx, group, zone, "probe", armdns.RecordTypeA, &armdns.RecordSetsClientDeleteOptions{IfMatch: stale})
	ask("deleting a set that changed", err)
	_, err = p.records.CreateOrUpdate(ctx, group, zone, "probe", armdns.RecordTypeCNAME, alias, onlyNew)
	ask("making a CNAME beside another set", err)

	if err := assign(t, p, zone, principal); err != nil {
		t.Fatal(err)
	}
	ask("making a role assignment that exists", assign(t, p, zone, principal))
	return answers
}

func scopeOf(t *testing.T, p *provider, zone string) string {
	t.Helper()
	found, err := p.getZone(t.Context(), zone)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimPrefix(value(found.ID), "/")
}

// assignment is the driver's role for a principal, without the driver's mark.
func (p *provider) assignment(principal string) armauthorization.RoleAssignmentCreateParameters {
	return armauthorization.RoleAssignmentCreateParameters{Properties: &armauthorization.RoleAssignmentProperties{
		PrincipalID: &principal, PrincipalType: to.Ptr(armauthorization.PrincipalTypeServicePrincipal),
		RoleDefinitionID: to.Ptr("/subscriptions/" + p.SubscriptionID + "/providers/Microsoft.Authorization/roleDefinitions/" + zoneContributor),
	}}
}

// assign gives the principal the driver's role on the zone as someone else would, for the length of the test.
func assign(t *testing.T, p *provider, zone, principal string) error {
	t.Helper()
	made, err := p.roles.Create(t.Context(), scopeOf(t, p, zone), uuid.NewString(), p.assignment(principal), nil)
	if err != nil {
		return err
	}
	t.Cleanup(func() {
		if _, err := p.roles.DeleteByID(context.WithoutCancel(t.Context()), strings.TrimPrefix(value(made.ID), "/"), nil); err != nil {
			t.Errorf("the role assignment %s is left: %v", value(made.ID), err)
		}
	})
	return nil
}

// foreignGrant does to a real assignment what the conformance test does when its setup has a ForeignPrincipal, and
// logs how long Azure takes to list a new assignment.
func foreignGrant(t *testing.T, p *provider, conn grpc.ClientConnInterface, account *adiv1.Provider, zone, principal string) {
	if err := assign(t, p, zone, principal); err != nil {
		t.Fatal(err)
	}
	held := func() int {
		t.Helper()
		found, err := p.assignments(t.Context(), zone, "/"+scopeOf(t, p, zone))
		if err != nil {
			t.Fatal(err)
		}
		return len(found)
	}
	start := time.Now()
	for held() == 0 {
		if time.Since(start) > 5*time.Minute {
			t.Fatal("Azure does not list the role assignment after 5 minutes")
		}
		time.Sleep(time.Second)
	}
	t.Logf("a role assignment is listed after %s", time.Since(start).Round(time.Millisecond))

	d := adiv1.NewDriverClient(conn)
	if _, err := d.WriterGrant(t.Context(), &adiv1.WriterGrantRequest{Provider: account, Zone: zone, Principal: principal}); err != nil {
		t.Errorf("writer-grant: %v", err)
	}
	listed, err := d.WriterGrantList(t.Context(), &adiv1.WriterGrantListRequest{Provider: account, Zone: zone})
	if err != nil || len(listed.GetGrants()) != 1 || listed.GetGrants()[0].GetPrincipal() != principal || listed.GetGrants()[0].GetDriverMade() {
		t.Errorf("writer-grant-list: got %v, %v, want one foreign grant", listed.GetGrants(), err)
	}
	if _, err := d.WriterRevoke(t.Context(), &adiv1.WriterRevokeRequest{Provider: account, Zone: zone, Principal: principal}); err != nil {
		t.Errorf("writer-revoke: %v", err)
	}
	if held() != 1 {
		t.Error("the principal lost the other's role assignment")
	}
}
