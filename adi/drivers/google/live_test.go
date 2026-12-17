// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package google

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/api/dns/v1"
	"google.golang.org/api/googleapi"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/adi/sdk/client"
	"github.com/a-h-i/autark8s/adi/sdk/conformance"
)

// sandbox is the account a live test runs on, and the service account it grants to, with a login as it.
type sandbox struct {
	admin, writer *adiv1.Provider
	principal     string
}

// TestLive runs the conformance test on a throwaway zone at Google, logs what each operation takes, compares Google's
// errors with the fake's, and acts as a writer. It runs only with ADI_GOOGLE_LIVE=1, on the project the environment names.
func TestLive(t *testing.T) {
	if os.Getenv("ADI_GOOGLE_LIVE") != "1" {
		t.Skip("ADI_GOOGLE_LIVE is not 1")
	}
	live(t, http.DefaultTransport, environment(t))
}

func fakeSandbox(t *testing.T) sandbox {
	t.Helper()
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("token"), 0o600); err != nil {
		t.Fatal(err)
	}
	return sandbox{admin: federated(t, file, ""), writer: federated(t, file, principal), principal: principal}
}

// TestLiveOnTheFake keeps the live test itself working, and its clean-up with it.
func TestLiveOnTheFake(t *testing.T) {
	for name, may := range map[string]bool{"as the writer": true, "without the right to act as it": false} {
		t.Run(name, func(t *testing.T) {
			c := newCloud()
			c.mayImpersonate = may
			t.Run("live", func(t *testing.T) { live(t, c, fakeSandbox(t)) })
			if len(c.zones) != 0 {
				t.Errorf("%d zones are left", len(c.zones))
			}
		})
	}
}

func TestLiveDeletesWhatAKilledRunLeft(t *testing.T) {
	old, recent := liveZone(time.Now().Add(-2*time.Hour)), liveZone(time.Now().Add(-30*time.Minute))
	kept := []string{recent, "adi-live-mine.invalid", "x-" + old, zone}
	c := newCloud(append([]string{old, "new." + old}, kept...)...)
	c.zone(old).put(&dns.ResourceRecordSet{Name: "a." + old + ".", Type: "A", Ttl: 60, Rrdatas: []string{"192.0.2.1"}})
	t.Run("live", func(t *testing.T) { live(t, c, fakeSandbox(t)) })
	var want []string
	for _, name := range kept {
		want = append(want, resourceName(name))
	}
	slices.Sort(want)
	if got := slices.Sorted(maps.Keys(c.zones)); !slices.Equal(got, want) {
		t.Errorf("got the zones %v, want %v", got, want)
	}
}

// externalAccount is a workload identity federation's configuration, as `gcloud iam workload-identity-pools
// create-cred-config` writes it.
func externalAccount(audience, file, as string) map[string]any {
	config := map[string]any{
		"type":               "external_account",
		"audience":           audience,
		"subject_token_type": "urn:ietf:params:oauth:token-type:jwt",
		"token_url":          "https://sts.googleapis.com/v1/token",
		"credential_source":  map[string]any{"file": file},
	}
	if as != "" {
		config["service_account_impersonation_url"] = "https://iamcredentials.googleapis.com/v1/projects/-/serviceAccounts/" + as + ":generateAccessToken"
	}
	return config
}

func environment(t *testing.T) sandbox {
	t.Helper()
	variable := func(name string) string {
		value := os.Getenv(name)
		if value == "" {
			t.Fatalf("%s is not set", name)
		}
		return value
	}
	settings, err := structpb.NewStruct(map[string]any{"project_id": variable("GCP_PROJECT_ID")})
	if err != nil {
		t.Fatal(err)
	}
	account := func(as string) *adiv1.Provider {
		text, err := json.Marshal(externalAccount("//iam.googleapis.com/"+variable("GCP_WORKLOAD_IDENTITY_PROVIDER"), variable("ADI_GOOGLE_TOKEN_FILE"), as))
		if err != nil {
			t.Fatal(err)
		}
		return &adiv1.Provider{Settings: settings, Credentials: map[string]string{"credentials_json": string(text)}}
	}
	writer := variable("ADI_GOOGLE_WRITER")
	return sandbox{admin: account(""), writer: account(writer), principal: writer}
}

func live(t *testing.T, transport http.RoundTripper, s sandbox) {
	d := driver("live", transport)
	p := openProvider(t, d, s.admin)
	conn := &stopwatch{ClientConnInterface: client.InProcess(d), took: map[string][]time.Duration{}}
	t.Cleanup(func() { conn.report(t) })
	// The file's token is too old for another login by the end of the test.
	refusal := loginAs(t, conn, s.writer)

	zone := liveZone(time.Now())
	sweep(t, p, conn, s.admin)
	for _, name := range []string{zone, "new." + zone} {
		t.Cleanup(func() { deleteZone(t, conn, s.admin, name) })
	}
	t.Logf("the zone is %s", zone)
	if _, err := adiv1.NewDriverClient(conn).ZoneEnsure(t.Context(), &adiv1.ZoneEnsureRequest{Provider: s.admin, Zone: zone}); err != nil {
		t.Fatal(err)
	}

	t.Run("errors", func(t *testing.T) { compareErrors(t, p, zone, s.principal) })
	t.Run("text keeps its bytes", func(t *testing.T) { textBytes(t, conn, s.admin, zone) })
	t.Run("conformance", func(t *testing.T) {
		conformance.Run(t, conformance.Setup{Driver: conn, Provider: s.admin, Zone: zone, NewZone: "new." + zone, Principal: s.principal})
	})
	// Before the grant from someone else, which lets the writer do more and can work for a while after it is gone.
	t.Run("as the writer", func(t *testing.T) {
		if refusal != nil {
			t.Skipf("the right to act as %s is missing: %v", s.principal, refusal)
		}
		asWriter(t, conn, s, zone)
	})
	t.Run("a grant from someone else", func(t *testing.T) { foreignGrant(t, p, conn, s, zone) })
}

// loginAs logs in, so that the driver holds an access token, and gives the reason when Google refuses.
func loginAs(t *testing.T, conn grpc.ClientConnInterface, account *adiv1.Provider) error {
	t.Helper()
	_, err := adiv1.NewDriverClient(conn).RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: account, Zone: "adi-live-login.invalid"})
	if is(err, sdk.Unauthenticated) {
		return err
	}
	if !is(err, sdk.PermissionDenied) {
		t.Errorf("listing a zone's records with no right gives %v, want permission-denied", err)
	}
	return nil
}

const (
	// made is how a zone's name says when it was made.
	made = "20060102-150405"
	// leftover is longer than a live run takes.
	leftover = time.Hour
)

var liveName = regexp.MustCompile(`^(?:new\.)?adi-live-(\d{8}-\d{6})-[a-z0-9]+\.invalid$`)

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

// sweep deletes the zones that killed runs left.
func sweep(t *testing.T, p *provider, conn grpc.ClientConnInterface, account *adiv1.Provider) {
	t.Helper()
	var left []string
	err := p.dns.ManagedZones.List(p.ProjectID).Pages(t.Context(), func(page *dns.ManagedZonesListResponse) error {
		for _, zone := range page.ManagedZones {
			name := liveName.FindStringSubmatch(strings.TrimSuffix(zone.DnsName, "."))
			if name == nil {
				continue
			}
			if at, err := time.Parse(made, name[1]); err == nil && time.Since(at) >= leftover {
				left = append(left, name[0])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(failed(err, "listing the zones"))
	}
	for _, name := range left {
		t.Logf("deleting %s, which an earlier run left", name)
		deleteZone(t, conn, account, name)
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

// answered is how Google, or its fake, refuses a call.
type answered struct {
	status  int
	reason  string
	code    sdk.Code
	message string
}

func answerOf(err error) answered {
	var refused *googleapi.Error
	if errors.As(err, &refused) {
		a := answered{status: refused.Code, code: code(refused), message: refused.Message}
		if len(refused.Errors) > 0 {
			a.reason = refused.Errors[0].Reason
		}
		return a
	}
	if err != nil {
		return answered{message: err.Error()}
	}
	return answered{}
}

// compareErrors holds the fake to what Google answers.
func compareErrors(t *testing.T, p *provider, zone, principal string) {
	fake := probe(t, openProvider(t, newCloud(zone).driver(), fakeSandbox(t).admin), zone, principal)
	real := probe(t, p, zone, principal)
	for _, name := range slices.Sorted(maps.Keys(real)) {
		got, want := real[name], fake[name]
		t.Logf("%s: Google answers %d %q, taken as %q: %s", name, got.status, got.reason, got.code, got.message)
		// A reason counts only where the driver reads it.
		if got.status != want.status || got.code != want.code || (want.reason == "containerNotEmpty" && got.reason != want.reason) {
			t.Errorf("%s: Google answers %+v, and its fake %+v", name, got, want)
		}
	}
}

// probe makes the calls the driver counts on Google to refuse, in a zone with nothing in it.
func probe(t *testing.T, p *provider, zone, principal string) map[string]answered {
	t.Helper()
	ctx, resource, missing := t.Context(), resourceName(zone), "adi-live-missing"
	set := func(kind, value string) *dns.ResourceRecordSet {
		return &dns.ResourceRecordSet{Name: "probe." + zone + ".", Type: kind, Ttl: 60, Rrdatas: []string{value}}
	}
	change := func(additions, deletions []*dns.ResourceRecordSet) error {
		_, err := p.dns.Changes.Create(p.ProjectID, resource, &dns.Change{Additions: additions, Deletions: deletions}).Context(ctx).Do()
		return err
	}
	existing := []*dns.ResourceRecordSet{set("A", "192.0.2.1")}
	if err := change(existing, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = p.dns.Changes.Create(p.ProjectID, resource, &dns.Change{Deletions: existing}).Context(context.WithoutCancel(ctx)).Do()
	})
	answers := map[string]answered{}
	ask := func(name string, err error) { answers[name] = answerOf(err) }

	_, err := p.dns.ManagedZones.Get(p.ProjectID, missing).Context(ctx).Do()
	ask("reading a missing zone", err)
	_, err = p.dns.ManagedZones.Create(p.ProjectID, &dns.ManagedZone{Name: resource, DnsName: zone + ".", Description: "probe"}).Context(ctx).Do()
	ask("making a zone that exists", err)
	ask("deleting a zone with records", p.dns.ManagedZones.Delete(p.ProjectID, resource).Context(ctx).Do())
	_, err = p.dns.ResourceRecordSets.List(p.ProjectID, missing).Context(ctx).Do()
	ask("listing a missing zone", err)
	ask("making a set that exists", change(existing, nil))
	ask("deleting a set that changed", change(nil, []*dns.ResourceRecordSet{set("A", "192.0.2.2")}))
	ask("deleting a missing set", change(nil, []*dns.ResourceRecordSet{set("AAAA", "2001:db8::1")}))
	ask("making a CNAME beside another set", change([]*dns.ResourceRecordSet{set("CNAME", "target.example.com.")}, nil))

	stale, err := p.policy(ctx, zone, p.resource(&dns.ManagedZone{Name: resource}))
	if err != nil {
		t.Fatal(err)
	}
	reader := &dns.GoogleIamV1Binding{Role: "roles/dns.reader", Members: []string{memberPrefix + principal}}
	bind(t, p, zone, reader)
	stale.Version = conditions
	stale.Bindings = append(stale.Bindings, reader)
	write := func() error {
		_, err := p.dns.ManagedZones.SetIamPolicy(p.resource(&dns.ManagedZone{Name: resource}), &dns.GoogleIamV1SetIamPolicyRequest{Policy: stale}).Context(ctx).Do()
		return err
	}
	ask("writing over a policy that changed", write())
	fresh, err := p.policy(ctx, zone, p.resource(&dns.ManagedZone{Name: resource}))
	if err != nil {
		t.Fatal(err)
	}
	// Only the etag differs, so it is what the refusal was for.
	stale.Etag = fresh.Etag
	if err := write(); err != nil {
		t.Errorf("the same write with the policy's own etag fails: %v", err)
	}
	return answers
}

// bind adds a binding with no condition to the zone's policy, as someone else would, for the length of the test.
func bind(t *testing.T, p *provider, zone string, added *dns.GoogleIamV1Binding) {
	t.Helper()
	if err := p.changePolicy(t.Context(), zone, func(policy *dns.GoogleIamV1Policy) bool {
		policy.Bindings = append(policy.Bindings, added)
		return true
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.changePolicy(context.WithoutCancel(t.Context()), zone, func(policy *dns.GoogleIamV1Policy) bool {
			policy.Bindings = slices.DeleteFunc(policy.Bindings, func(binding *dns.GoogleIamV1Binding) bool {
				return binding.Role == added.Role && binding.Condition == nil
			})
			return true
		}); err != nil {
			t.Error(err)
		}
	})
}

func textBytes(t *testing.T, conn grpc.ClientConnInterface, account *adiv1.Provider, zone string) {
	d := adiv1.NewDriverClient(conn)
	for _, text := range []string{"x" + strings.Repeat("é", 300), "tab\tand\nline"} {
		set := &adiv1.RecordSet{Name: "adi-live-text." + zone, Type: "TXT", Ttl: 60, Values: []string{text}}
		for _, step := range []struct {
			change *adiv1.Change
			want   int
		}{{create(set), 1}, {remove(set), 0}} {
			if _, err := d.RecordsApply(t.Context(), &adiv1.RecordsApplyRequest{Provider: account, Zone: zone, Changes: []*adiv1.Change{step.change}}); err != nil {
				t.Fatal(err)
			}
			listed, err := d.RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: account, Zone: zone})
			if err != nil {
				t.Fatal(err)
			}
			held := slices.ContainsFunc(listed.GetRecords(), func(got *adiv1.RecordSet) bool { return proto.Equal(got, set) })
			if held != (step.want == 1) {
				t.Errorf("%.20q: the zone holds %v", text, listed.GetRecords())
			}
		}
	}
}

// foreignGrant does to a real binding what the conformance test does when its setup has a ForeignPrincipal.
func foreignGrant(t *testing.T, p *provider, conn grpc.ClientConnInterface, s sandbox, zone string) {
	member := memberPrefix + s.principal
	bind(t, p, zone, &dns.GoogleIamV1Binding{Role: adminRole, Members: []string{member}})
	d := adiv1.NewDriverClient(conn)
	if _, err := d.WriterGrant(t.Context(), &adiv1.WriterGrantRequest{Provider: s.admin, Zone: zone, Principal: s.principal}); err != nil {
		t.Errorf("writer-grant: %v", err)
	}
	listed, err := d.WriterGrantList(t.Context(), &adiv1.WriterGrantListRequest{Provider: s.admin, Zone: zone})
	if err != nil || len(listed.GetGrants()) != 0 {
		t.Errorf("writer-grant-list: got %v, %v, want none", listed.GetGrants(), err)
	}
	if _, err := d.WriterRevoke(t.Context(), &adiv1.WriterRevokeRequest{Provider: s.admin, Zone: zone, Principal: s.principal}); err != nil {
		t.Errorf("writer-revoke: %v", err)
	}
	policy, err := p.policy(t.Context(), zone, p.resource(&dns.ManagedZone{Name: resourceName(zone)}))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(policy.Bindings, func(binding *dns.GoogleIamV1Binding) bool {
		return binding.Role == adminRole && binding.Condition == nil && slices.Contains(binding.Members, member)
	}) {
		t.Error("the principal lost the other's binding")
	}
}

// propagation is how long Google may take until a policy works.
const propagation = 10 * time.Minute

// asWriter acts as the service account that has only a writer grant, through the driver.
func asWriter(t *testing.T, conn grpc.ClientConnInterface, s sandbox, zone string) {
	d := adiv1.NewDriverClient(conn)
	if _, err := d.WriterGrant(t.Context(), &adiv1.WriterGrantRequest{Provider: s.admin, Zone: zone, Principal: s.principal}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := d.WriterRevoke(context.WithoutCancel(t.Context()), &adiv1.WriterRevokeRequest{Provider: s.admin, Zone: zone, Principal: s.principal}); err != nil {
			t.Error(err)
		}
	})
	set := &adiv1.RecordSet{Name: "adi-live-writer." + zone, Type: "A", Ttl: 60, Values: []string{"192.0.2.1"}}
	write := func(change *adiv1.Change) error {
		_, err := d.RecordsApply(t.Context(), &adiv1.RecordsApplyRequest{Provider: s.writer, Zone: zone, Changes: []*adiv1.Change{change}})
		return err
	}
	start := time.Now()
	err := write(create(set))
	for is(err, sdk.PermissionDenied) && time.Since(start) < propagation {
		time.Sleep(5 * time.Second)
		err = write(create(set))
	}
	if err != nil {
		t.Fatalf("after %s the writer can't write: %v", time.Since(start).Round(time.Second), err)
	}
	t.Logf("a writer grant works after %s", time.Since(start).Round(time.Second))
	listed, err := d.RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: s.writer, Zone: zone})
	if err != nil || !slices.ContainsFunc(listed.GetRecords(), func(got *adiv1.RecordSet) bool { return proto.Equal(got, set) }) {
		t.Errorf("the writer lists %v, %v, want its record", listed.GetRecords(), err)
	}

	_, err = d.ZoneDelete(t.Context(), &adiv1.ZoneDeleteRequest{Provider: s.writer, Zone: zone})
	wantError(t, err, sdk.PermissionDenied, false, "deleting the zone")
	_, err = d.WriterGrant(t.Context(), &adiv1.WriterGrantRequest{Provider: s.writer, Zone: zone, Principal: s.principal})
	wantError(t, err, sdk.PermissionDenied, false, "who may write the zone")
	if err := write(remove(set)); err != nil {
		t.Errorf("the writer can't delete its record: %v", err)
	}
}
