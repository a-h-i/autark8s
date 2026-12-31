// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package azure

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/to"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/authorization/armauthorization/v2"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/dns/armdns"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/adi/sdk/client"
	"github.com/a-h-i/autark8s/adi/sdk/conformance"
)

const (
	zone      = "example.com"
	zoneID    = groupID + "/providers/Microsoft.Network/dnszones/" + zone
	principal = "11111111-1111-1111-1111-111111111111"
	foreign   = "22222222-2222-2222-2222-222222222222"
	secret    = "sentinel-client-secret"
)

// account is the settings and credentials of the cloud's one subscription.
func account(t *testing.T) *adiv1.Provider {
	t.Helper()
	given, err := structpb.NewStruct(map[string]any{"subscription_id": subscription, "resource_group": resourceGroup})
	if err != nil {
		t.Fatal(err)
	}
	return &adiv1.Provider{Settings: given, Credentials: map[string]string{
		"tenant_id": "33333333-3333-3333-3333-333333333333", "client_id": "44444444-4444-4444-4444-444444444444", "client_secret": secret,
	}}
}

func connect(t *testing.T, c *cloud) adiv1.DriverClient {
	t.Helper()
	return adiv1.NewDriverClient(client.InProcess(c.driver()))
}

func apply(t *testing.T, c *cloud, changes ...*adiv1.Change) error {
	t.Helper()
	_, err := connect(t, c).RecordsApply(t.Context(), &adiv1.RecordsApplyRequest{Provider: account(t), Zone: zone, Changes: changes})
	return err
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

func wantError(t *testing.T, err error, code sdk.Code, retryable bool, text string) {
	t.Helper()
	var failure *sdk.Error
	if !errors.As(err, &failure) || failure.Code != code || failure.Retryable != retryable || !strings.Contains(failure.Message, text) {
		t.Errorf("got %#v, want the code %s, retryable %t, and %q in the message", err, code, retryable, text)
	}
}

func TestConformance(t *testing.T) {
	c := newCloud(zone)
	c.assign(zoneID, foreign, zoneContributor)
	conformance.Run(t, conformance.Setup{
		Driver: client.InProcess(c.driver()), Provider: account(t),
		Zone: zone, NewZone: "new." + zone, Principal: principal,
		ForeignPrincipal: foreign,
		ForeignHeld:      func() bool { return len(c.assignments) == 1 && *c.assignments[0].Properties.PrincipalID == foreign },
	})
}

// The wait Azure asks for here doesn't fit in the operation, so the driver fails with unavailable.
func TestConformanceSendsAThrottledCallAgain(t *testing.T) {
	c := newCloud(zone)
	conformance.Run(t, conformance.Setup{
		Driver: client.InProcess(driver("test", &throttledOnce{Transporter: c.transport()})), Provider: account(t),
		Zone: zone, NewZone: "new." + zone, Principal: principal,
	})
}

func TestAConflictInABatchWritesNothing(t *testing.T) {
	c := newCloud(zone)
	if err := apply(t, c, create(address("taken", "192.0.2.1"))); err != nil {
		t.Fatal(err)
	}
	before := c.writes
	wantError(t, apply(t, c, create(address("free", "192.0.2.1")), create(address("taken", "192.0.2.2"))), sdk.Conflict, false, "taken.example.com")
	if c.writes != before {
		t.Errorf("the batch wrote %d sets, want none", c.writes-before)
	}
}

func TestTheLargestBatchFitsInItsTimeLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newCloud(zone)
		c.latency = 400 * time.Millisecond
		var creates, replaces []*adiv1.Change
		for i := range sdk.MaxChanges {
			name := "many-" + strconv.Itoa(i)
			creates = append(creates, create(address(name, "192.0.2.1")))
			alias := &adiv1.RecordSet{Name: name + "." + zone, Type: "CNAME", Ttl: 60, Values: []string{"target.example.net"}}
			if i < sdk.MaxChanges/2 {
				replaces = append(replaces, create(alias), &adiv1.Change{Change: &adiv1.Change_Delete{Delete: address(name, "192.0.2.1")}})
			}
		}
		if err := apply(t, c, creates...); err != nil {
			t.Fatalf("creating: %v", err)
		}
		if err := apply(t, c, replaces...); err != nil {
			t.Fatalf("replacing half by another type: %v", err)
		}
	})
}

func TestASetThatChangesDuringTheCallIsNotOverwritten(t *testing.T) {
	old, wanted := address("a", "192.0.2.1"), address("a", "192.0.2.2")
	theirs := &armdns.RecordSetProperties{TTL: to.Ptr[int64](60), ARecords: []*armdns.ARecord{{IPv4Address: to.Ptr("192.0.2.9")}}}
	for name, tc := range map[string]struct {
		existing []*adiv1.Change
		change   *adiv1.Change
	}{
		"create": {nil, create(wanted)},
		"update": {[]*adiv1.Change{create(old)}, update(old, wanted)},
		"delete": {[]*adiv1.Change{create(old)}, &adiv1.Change{Change: &adiv1.Change_Delete{Delete: old}}},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCloud(zone)
			if err := apply(t, c, tc.existing...); err != nil {
				t.Fatal(err)
			}
			c.beforeWrite = func() { c.put(zone, "a", "A", theirs) }
			wantError(t, apply(t, c, tc.change), sdk.Conflict, true, "changed during the call")
			if got := c.zones[zone]["a/A"]; got == nil || got.Properties != theirs {
				t.Errorf("the zone holds %v, want the other writer's set", got)
			}
		})
	}
}

func TestAnUpdateKeepsTheSetsMetadata(t *testing.T) {
	c := newCloud(zone)
	c.put(zone, "a", "A", &armdns.RecordSetProperties{
		TTL: to.Ptr[int64](60), ARecords: []*armdns.ARecord{{IPv4Address: to.Ptr("192.0.2.1")}}, Metadata: map[string]*string{"owner": to.Ptr("someone")},
	})
	if err := apply(t, c, update(address("a", "192.0.2.1"), address("a", "192.0.2.2"))); err != nil {
		t.Fatal(err)
	}
	got := c.zones[zone]["a/A"].Properties
	if value(got.ARecords[0].IPv4Address) != "192.0.2.2" || value(got.Metadata["owner"]) != "someone" {
		t.Errorf("got %v with the metadata %v, want the new address and the old metadata", value(got.ARecords[0].IPv4Address), got.Metadata)
	}
}

func TestAnAliasIsListedWithNoValues(t *testing.T) {
	c := newCloud(zone)
	c.put(zone, "cdn", "A", &armdns.RecordSetProperties{TTL: to.Ptr[int64](60), TargetResource: &armdns.SubResource{ID: to.Ptr(groupID + "/providers/Microsoft.Network/publicIPAddresses/ip")}})
	got, err := connect(t, c).RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: account(t), Zone: zone})
	want := &adiv1.RecordsListResponse{Records: []*adiv1.RecordSet{{Name: "cdn." + zone, Type: "A", Ttl: 60}}}
	if err != nil || !proto.Equal(got, want) {
		t.Errorf("got %v, %v, want %v", got, err, want)
	}
}

func TestALongTextIsSplitBetweenCharacters(t *testing.T) {
	text := "x" + strings.Repeat("é", 300)
	joined := ""
	for _, part := range split(text) {
		if len(*part) > maxString || !strings.HasSuffix(*part, "é") {
			t.Errorf("a string of %d bytes ends in %q", len(*part), (*part)[len(*part)-1:])
		}
		joined += *part
	}
	if joined != text {
		t.Error("the strings don't join to the text")
	}
}

func TestATypeAzureLacksIsUnsupported(t *testing.T) {
	set := &adiv1.RecordSet{Name: "a." + zone, Type: "SSHFP", Values: []string{"1 1 abcd"}}
	wantError(t, apply(t, newCloud(zone), create(set)), sdk.Unsupported, false, "no record type SSHFP")
}

func TestAZoneMadeDuringTheCallIsNotOurs(t *testing.T) {
	c := newCloud()
	c.beforeWrite = func() { c.addZone(zone) }
	got, err := connect(t, c).ZoneEnsure(t.Context(), &adiv1.ZoneEnsureRequest{Provider: account(t), Zone: zone})
	if err != nil || got.GetCreated() || len(got.GetZone().GetNameServers()) != 2 {
		t.Errorf("got %v, %v, want the other's zone with created false", got, err)
	}
}

func grant(t *testing.T, c *cloud, principal string) error {
	t.Helper()
	_, err := connect(t, c).WriterGrant(t.Context(), &adiv1.WriterGrantRequest{Provider: account(t), Zone: zone, Principal: principal})
	return err
}

func TestAGrantIsARoleAssignmentOnTheZone(t *testing.T) {
	c := newCloud(zone)
	// Neither a right on the resource group nor another role on the zone is a grant on the zone.
	c.assign(groupID, principal, zoneContributor)
	c.assign(zoneID, principal, "00000000-0000-0000-0000-00000000beef")
	if err := grant(t, c, principal); err != nil {
		t.Fatal(err)
	}
	if len(c.assignments) != 3 {
		t.Fatalf("the cloud holds %d assignments, want 3", len(c.assignments))
	}
	got := c.assignments[2].Properties
	want := map[string][2]string{
		"scope":          {value(got.Scope), zoneID},
		"principal":      {value(got.PrincipalID), principal},
		"principal type": {string(value(got.PrincipalType)), string(armauthorization.PrincipalTypeServicePrincipal)},
		"role":           {value(got.RoleDefinitionID), "/subscriptions/" + subscription + "/providers/Microsoft.Authorization/roleDefinitions/" + zoneContributor},
		"description":    {value(got.Description), "autark8s-dns-azure: writer grant"},
	}
	for what, pair := range want {
		if pair[0] != pair[1] {
			t.Errorf("the %s is %q, want %q", what, pair[0], pair[1])
		}
	}
}

func TestAGrantMadeDuringTheCallStaysTheOthers(t *testing.T) {
	c := newCloud(zone)
	c.beforeWrite = func() { c.assign(zoneID, principal, zoneContributor) }
	if err := grant(t, c, principal); err != nil || len(c.assignments) != 1 || isOurs(zoneID, c.assignments[0]) {
		t.Errorf("got %v with %d assignments, want success with the other's alone", err, len(c.assignments))
	}
}

func TestACopiedDescriptionDoesNotMakeAGrantOurs(t *testing.T) {
	c := newCloud(zone)
	c.assign(zoneID, principal, zoneContributor)
	c.assignments[0].Properties.Description = to.Ptr(grantMark)
	driver := connect(t, c)
	listed, err := driver.WriterGrantList(t.Context(), &adiv1.WriterGrantListRequest{Provider: account(t), Zone: zone})
	if err != nil || len(listed.GetGrants()) != 1 || listed.GetGrants()[0].GetPrincipal() != principal || !listed.GetGrants()[0].GetForeign() {
		t.Errorf("writer-grant-list: got %v, %v, want one foreign grant", listed.GetGrants(), err)
	}
	if _, err := driver.WriterRevoke(t.Context(), &adiv1.WriterRevokeRequest{Provider: account(t), Zone: zone, Principal: principal}); err != nil || len(c.assignments) != 1 {
		t.Errorf("writer-revoke: got %v with %d assignments left, want success and 1", err, len(c.assignments))
	}
}

func TestAPrincipalIsAnObjectID(t *testing.T) {
	wantError(t, grant(t, newCloud(zone), "my-app"), sdk.InvalidArgument, false, "object id")
}

func TestRevokeInAMissingZoneSucceeds(t *testing.T) {
	_, err := connect(t, newCloud()).WriterRevoke(t.Context(), &adiv1.WriterRevokeRequest{Provider: account(t), Zone: zone, Principal: principal})
	if err != nil {
		t.Error(err)
	}
}

func TestAzuresErrors(t *testing.T) {
	for _, tc := range []struct {
		status    int
		code      string
		want      sdk.Code
		retryable bool
	}{
		{http.StatusUnauthorized, "InvalidAuthenticationToken", sdk.Unauthenticated, false},
		{http.StatusForbidden, "AuthorizationFailed", sdk.PermissionDenied, false},
		{http.StatusNotFound, "ResourceGroupNotFound", sdk.InvalidArgument, false},
		{http.StatusNotFound, "SubscriptionNotFound", sdk.InvalidArgument, false},
		{http.StatusTooManyRequests, "TooManyRequests", sdk.Unavailable, true},
		{http.StatusServiceUnavailable, "ServerTimeout", sdk.Unavailable, true},
		{http.StatusTeapot, "Teapot", sdk.Internal, false},
	} {
		t.Run(tc.code, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newCloud(zone)
				c.refuse.status, c.refuse.code = tc.status, tc.code
				driver := connect(t, c)
				_, err := driver.RecordsApply(t.Context(), &adiv1.RecordsApplyRequest{Provider: account(t), Zone: zone, Changes: []*adiv1.Change{create(address("a", "192.0.2.1"))}})
				wantError(t, err, tc.want, tc.retryable, tc.code)
				// A deletion takes a missing zone for done, and nothing else.
				_, err = driver.ZoneDelete(t.Context(), &adiv1.ZoneDeleteRequest{Provider: account(t), Zone: zone})
				wantError(t, err, tc.want, tc.retryable, tc.code)
			})
		})
	}
}

func TestTheAccountIsChecked(t *testing.T) {
	const oneOf = "exactly one of client_secret and federated_token_file"
	for name, tc := range map[string]struct {
		edit func(*adiv1.Provider)
		want string
	}{
		"a missing setting":     {func(p *adiv1.Provider) { delete(p.Settings.Fields, "resource_group") }, "the setting resource_group is missing"},
		"a misspelt setting":    {func(p *adiv1.Provider) { p.Settings.Fields["subscription"] = structpb.NewStringValue("x") }, `unknown field "subscription"`},
		"a missing credential":  {func(p *adiv1.Provider) { delete(p.Credentials, "client_id") }, "the credential client_id is missing"},
		"no way to log in":      {func(p *adiv1.Provider) { delete(p.Credentials, "client_secret") }, oneOf},
		"two ways to log in":    {func(p *adiv1.Provider) { p.Credentials["federated_token_file"] = "/sentinel/path" }, oneOf},
		"a malformed tenant id": {func(p *adiv1.Provider) { p.Credentials["tenant_id"] = "not a tenant" }, "the credentials: "},
	} {
		t.Run(name, func(t *testing.T) {
			p := account(t)
			tc.edit(p)
			_, err := adiv1.NewDriverClient(client.InProcess(Driver("test"))).RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: p, Zone: zone})
			wantError(t, err, sdk.InvalidArgument, false, tc.want)
			if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "/sentinel/path") {
				t.Errorf("%v holds a credential's value", err)
			}
		})
	}
}

// always is a server with one answer.
type always struct {
	status int
	header http.Header
	body   string
	calls  *int
}

func (a always) Do(request *http.Request) (*http.Response, error) {
	if a.calls != nil {
		*a.calls++
	}
	response := reply(a.status, a.body)
	response.Request = request
	for name, values := range a.header {
		response.Header[name] = values
	}
	return response, nil
}

func list(t *testing.T, d sdk.Driver) error {
	t.Helper()
	_, err := adiv1.NewDriverClient(client.InProcess(d)).RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: account(t), Zone: zone})
	return err
}

func TestAzuresMessageReachesTheCaller(t *testing.T) {
	for name, body := range map[string]string{
		"as Azure Resource Manager writes it": `{"error": {"code": "AuthorizationFailed", "message": "The client does not have authorization."}}`,
		"with no error object":                `{"code": "AuthorizationFailed", "message": "The client does not have authorization."}`,
	} {
		t.Run(name, func(t *testing.T) {
			err := list(t, driver("test", transport{login: entra{}, dns: always{status: http.StatusForbidden, body: body}}))
			wantError(t, err, sdk.PermissionDenied, false, "listing the records of example.com: AuthorizationFailed: The client does not have authorization.")
		})
	}
}

func TestAListWaitsForAzuresLimitToPass(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := driver("test", &busy{Transporter: newCloud(zone).transport(), lists: 3})
		for range 10 {
			time.Sleep(10 * time.Second)
			if err := list(t, d); err != nil {
				t.Fatal(err)
			}
		}
	})
}

// Azure's throttling reaches the caller as itself, when waiting as Azure asks would pass the operation's time limit.
func TestThrottling(t *testing.T) {
	for name, tc := range map[string]struct {
		header http.Header
		calls  int
		within time.Duration
		hint   string
	}{
		"with a Retry-After over the limit": {http.Header{"Retry-After": {"60"}}, 1, 0, " (Azure asks to wait 1m0s)"},
		"with one that fits once":           {http.Header{"Retry-After": {"30"}}, 2, 30 * time.Second, " (Azure asks to wait 30s)"},
		"with a short Retry-After":          {http.Header{"Retry-After": {"1"}}, 3, 2 * time.Second, " (Azure asks to wait 1s)"},
		"with none":                         {nil, 3, 4 * time.Second, ""},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				calls, start := 0, time.Now()
				answer := always{http.StatusTooManyRequests, tc.header, `{"error": {"code": "TooManyRequests", "message": "Slow down."}}`, &calls}
				wantError(t, list(t, driver("test", transport{login: entra{}, dns: answer})), sdk.Unavailable, true, "TooManyRequests: Slow down."+tc.hint)
				if took := time.Since(start); calls != tc.calls || took > tc.within {
					t.Errorf("%d calls in %s, want %d within %s", calls, took, tc.calls, tc.within)
				}
			})
		})
	}
}

func TestLogin(t *testing.T) {
	for name, tc := range map[string]struct {
		refusal   *http.Response
		want      sdk.Code
		retryable bool
		text      string
	}{
		"refused": {reply(http.StatusUnauthorized, `{"error": "invalid_client", "error_description": "AADSTS7000215: Invalid client secret provided.\r\nTrace ID: x"}`),
			sdk.Unauthenticated, false, "refused the service principal: AADSTS7000215: Invalid client secret provided."},
		"down": {reply(http.StatusServiceUnavailable, `{}`), sdk.Unavailable, true, "for now"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				err := list(t, driver("test", transport{login: entra{refusal: tc.refusal}}))
				wantError(t, err, tc.want, tc.retryable, tc.text)
				if strings.Contains(err.Error(), secret) {
					t.Error("the message holds the client secret")
				}
			})
		})
	}
}

func TestEveryDescribedKeyDecodes(t *testing.T) {
	conformance.Decodes(t, Driver("test").Description, &settings{}, &credentials{})
}

func TestDescribeWithEachWayToSignIn(t *testing.T) {
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("token"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := client.InProcess(newCloud(zone).driver())
	conformance.Describe(t, d, federate(t, file))
	conformance.Omissions(t, d, federate(t, file))
	conformance.Omissions(t, d, account(t))
	got, err := adiv1.NewDriverClient(d).Describe(t.Context(), &adiv1.DescribeRequest{})
	if err != nil || got.GetCredentialGroups()[0].GetCredentials()[0].GetName() != "client_secret" {
		t.Errorf("got %v, %v, want the client secret offered first", got, err)
	}
}

// federate makes the account log in with a token file.
func federate(t *testing.T, file string) *adiv1.Provider {
	t.Helper()
	p := account(t)
	delete(p.Credentials, "client_secret")
	p.Credentials["federated_token_file"] = file
	return p
}

func TestTheFederatedTokenIsReadOnEachLogin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var sent []string
		empty := always{status: http.StatusOK, body: `{"value": []}`}
		driver := adiv1.NewDriverClient(client.InProcess(driver("test", transport{login: entra{assertions: &sent}, dns: empty})))
		file := filepath.Join(t.TempDir(), "token")
		for _, token := range []string{"first", "rotated"} {
			if err := os.WriteFile(file, []byte(token+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if _, err := driver.RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: federate(t, file), Zone: zone}); err != nil {
					t.Fatal(err)
				}
			}
			// Past the access token's hour.
			time.Sleep(2 * time.Hour)
		}
		if want := []string{"first", "rotated"}; !slices.Equal(sent, want) {
			t.Errorf("the logins sent %q, want %q", sent, want)
		}
	})
}

func TestAFederatedTokenThatCannotBeRead(t *testing.T) {
	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{
		filepath.Join(t.TempDir(), "missing"): "the file of the credential federated_token_file can't be read: no such file or directory",
		empty:                                 "the file of the credential federated_token_file is empty",
	} {
		_, err := adiv1.NewDriverClient(client.InProcess(driver("test", transport{login: entra{}}))).
			RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: federate(t, file), Zone: zone})
		wantError(t, err, sdk.InvalidArgument, false, want)
		if strings.Contains(err.Error(), file) {
			t.Errorf("%v names the file", err)
		}
	}
}
