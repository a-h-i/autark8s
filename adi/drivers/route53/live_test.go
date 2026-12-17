// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package route53

import (
	"cmp"
	"context"
	"crypto/rand"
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

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
	"github.com/aws/smithy-go"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/structpb"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/adi/sdk/client"
	"github.com/a-h-i/autark8s/adi/sdk/conformance"
)

// TestLive runs the conformance test on throwaway zones and IAM users at AWS, logs what each operation takes, and
// compares AWS's errors with the fake's. It runs only with ADI_ROUTE53_LIVE=1, on the account the environment names.
func TestLive(t *testing.T) {
	if os.Getenv("ADI_ROUTE53_LIVE") != "1" {
		t.Skip("ADI_ROUTE53_LIVE is not 1")
	}
	live(t, nil, environment(t))
}

// TestLiveOnTheFake keeps the live test itself working, and its clean-up with it.
func TestLiveOnTheFake(t *testing.T) {
	c := newCloud()
	t.Run("live", func(t *testing.T) { live(t, c, account()) })
	if len(c.zones) != 0 || len(c.users) != 0 || len(c.keys) != 0 {
		t.Errorf("%d zones, the users %v and %d access keys are left", len(c.zones), c.users, len(c.keys))
	}
}

func TestLiveDeletesWhatAKilledRunLeft(t *testing.T) {
	old, recent := liveName(time.Now().Add(-2*time.Hour)), liveName(time.Now().Add(-30*time.Minute))
	keptZones := []string{recent + ".invalid", "adi-live-mine.invalid", "x-" + old + ".invalid", zone}
	c := newCloud(append([]string{old + ".invalid", "new." + old + ".invalid"}, keptZones...)...)
	const users = "arn:aws:iam::" + accountID + ":user"
	keptUsers := []string{users + livePath + recent + "-writer", users + livePath + "mine", users + "/" + old + "-writer"}
	for _, user := range append([]string{users + livePath + old + "-foreign"}, keptUsers...) {
		c.addUser(user)
		c.users[user]["left"] = "{}"
		c.keys["AKIA"+user] = user
	}
	t.Run("live", func(t *testing.T) { live(t, c, account()) })
	var left []string
	for _, zone := range c.zones {
		left = append(left, strings.TrimSuffix(zone.name, "."))
	}
	if !slices.Equal(slices.Sorted(slices.Values(left)), slices.Sorted(slices.Values(keptZones))) {
		t.Errorf("got the zones %v, want %v", left, keptZones)
	}
	if got := slices.Sorted(maps.Keys(c.users)); !slices.Equal(got, slices.Sorted(slices.Values(keptUsers))) {
		t.Errorf("got the users %v, want %v", got, keptUsers)
	}
}

// environment is the account to test on, with the variables AWS's own tools read.
func environment(t *testing.T) *adiv1.Provider {
	t.Helper()
	variable := func(name string) string {
		value := os.Getenv(name)
		if value == "" {
			t.Fatalf("%s is not set", name)
		}
		return value
	}
	settings, err := structpb.NewStruct(map[string]any{"region": variable("AWS_REGION")})
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("AWS_ROLE_ARN") == "" {
		return &adiv1.Provider{Settings: settings, Credentials: map[string]string{
			"access_key_id": variable("AWS_ACCESS_KEY_ID"), "secret_access_key": variable("AWS_SECRET_ACCESS_KEY"),
		}}
	}
	return &adiv1.Provider{Settings: settings, Credentials: map[string]string{
		"role_arn": variable("AWS_ROLE_ARN"), "web_identity_token_file": variable("AWS_WEB_IDENTITY_TOKEN_FILE"),
	}}
}

const (
	// livePath is the path of the test's IAM users, the only ones the sandbox's role may touch.
	livePath = "/adi-live/"
	// made is how a name says when it was made.
	made = "20060102-150405"
	// leftover is longer than a live run takes.
	leftover = time.Hour
)

var liveNames = regexp.MustCompile(`^(?:(?:new|other|probe)\.)?adi-live-(\d{8}-\d{6})-[a-z0-9]+(?:\.invalid|-writer|-foreign)$`)

func liveName(at time.Time) string {
	return fmt.Sprintf("adi-live-%s-%s", at.UTC().Format(made), strings.ToLower(rand.Text()[:12]))
}

// isLeftover says whether a killed run left what has the name.
func isLeftover(name string) bool {
	found := liveNames.FindStringSubmatch(name)
	if found == nil {
		return false
	}
	at, err := time.Parse(made, found[1])
	return err == nil && time.Since(at) >= leftover
}

// run is one live run: the account, reached as the driver's caller does and as the driver does.
type run struct {
	conn    grpc.ClientConnInterface
	driver  adiv1.DriverClient
	account *adiv1.Provider
	aws     *provider
	// patience is how long IAM may take to show a change. Its fake shows one at once.
	patience time.Duration
}

func live(t *testing.T, transport aws.HTTPClient, account *adiv1.Provider) {
	d := driver("live", transport)
	opened, err := d.Open(t.Context(), account.GetSettings().AsMap(), account.GetCredentials())
	if err != nil {
		t.Fatal(err)
	}
	watch := &stopwatch{ClientConnInterface: client.InProcess(d), took: map[string][]time.Duration{}}
	t.Cleanup(func() { watch.report(t) })
	r := run{conn: watch, driver: adiv1.NewDriverClient(watch), account: account, aws: opened.(*provider)}
	if transport == nil {
		r.patience = 3 * time.Minute
	}
	r.sweep(t)

	name := liveName(time.Now())
	zone := name + ".invalid"
	t.Logf("the zone is %s", zone)
	for _, zone := range []string{zone, "new." + zone, "other." + zone, "probe." + zone} {
		t.Cleanup(func() { r.deleteZone(t, zone) })
	}
	for _, zone := range []string{zone, "other." + zone} {
		if _, err := r.driver.ZoneEnsure(t.Context(), &adiv1.ZoneEnsureRequest{Provider: account, Zone: zone}); err != nil {
			t.Fatal(err)
		}
	}
	writer, foreign := r.makeUser(t, name+"-writer"), r.makeUser(t, name+"-foreign")

	t.Run("errors", func(t *testing.T) { r.compareErrors(t, zone, writer) })
	t.Run("reading single sets", func(t *testing.T) { r.singleReads(t, zone) })
	t.Run("every type", func(t *testing.T) { r.everyType(t, zone) })
	t.Run("the names of ownership records", func(t *testing.T) { ownershipNames(t, r.conn, account, zone) })
	t.Run("conformance", func(t *testing.T) {
		found, err := r.aws.find(t.Context(), zone)
		if err != nil {
			t.Fatal(err)
		}
		r.putPolicy(t, foreign, "by-hand", policyDocument("aws", found))
		conformance.Run(t, conformance.Setup{
			Driver: r.conn, Provider: account, Zone: zone, NewZone: "new." + zone, Principal: writer,
			ForeignPrincipal: foreign,
			ForeignHeld: func() bool {
				held, err := r.aws.document(t.Context(), path.Base(foreign), "by-hand")
				return held != nil && err == nil
			},
		})
	})
	t.Run("a writer writes its zone and no other", func(t *testing.T) { r.write(t, d, zone, writer) })
}

func (r run) sweep(t *testing.T) {
	t.Helper()
	input := &route53.ListHostedZonesByNameInput{}
	for more := true; more; {
		page, err := r.aws.dns.ListHostedZonesByName(t.Context(), input)
		if err != nil {
			t.Fatal(failed(err, "listing the zones"))
		}
		for _, zone := range page.HostedZones {
			if name := plainName(aws.ToString(zone.Name)); isLeftover(name) {
				t.Logf("deleting the zone %s, which an earlier run left", name)
				r.deleteZone(t, name)
			}
		}
		more, input.DNSName, input.HostedZoneId = page.IsTruncated, page.NextDNSName, page.NextHostedZoneId
	}
	for pager := iam.NewListUsersPaginator(r.aws.iam, &iam.ListUsersInput{}); pager.HasMorePages(); {
		page, err := pager.NextPage(t.Context())
		if err != nil {
			t.Fatal(failed(err, "listing the IAM users"))
		}
		for _, user := range page.Users {
			if name := aws.ToString(user.UserName); strings.Contains(aws.ToString(user.Arn), ":user"+livePath) && isLeftover(name) {
				t.Logf("deleting the user %s, which an earlier run left", name)
				r.deleteUser(t, name)
			}
		}
	}
}

// deleteZone works after a failed test too, whose context has ended.
func (r run) deleteZone(t *testing.T, zone string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	for {
		_, err := r.driver.ZoneDelete(ctx, &adiv1.ZoneDeleteRequest{Provider: r.account, Zone: zone})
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

// makeUser makes an IAM user for the length of the test, and waits until IAM lists it.
func (r run) makeUser(t *testing.T, name string) string {
	t.Helper()
	made, err := r.aws.iam.CreateUser(t.Context(), &iam.CreateUserInput{UserName: &name, Path: aws.String(livePath)})
	if err != nil {
		t.Fatal(failed(err, "making the user %s", name))
	}
	t.Cleanup(func() { r.deleteUser(t, name) })
	arn := aws.ToString(made.User.Arn)
	r.within(t, "the user "+name+" is listed", func() error {
		listed, err := r.aws.iam.ListUsers(t.Context(), &iam.ListUsersInput{PathPrefix: aws.String(livePath), MaxItems: aws.Int32(1000)})
		if err != nil {
			return err
		}
		for _, user := range listed.Users {
			if aws.ToString(user.Arn) == arn {
				return nil
			}
		}
		return errors.New("it is not listed")
	})
	return arn
}

// deleteUser deletes a user with its access keys and its policies.
func (r run) deleteUser(t *testing.T, name string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	left := func(err error) {
		if err != nil && !answered(err, "NoSuchEntity") {
			t.Errorf("the user %s may be left, delete it by hand: %v", name, err)
		}
	}
	keys, err := r.aws.iam.ListAccessKeys(ctx, &iam.ListAccessKeysInput{UserName: &name})
	left(err)
	if err == nil {
		for _, key := range keys.AccessKeyMetadata {
			_, err := r.aws.iam.DeleteAccessKey(ctx, &iam.DeleteAccessKeyInput{UserName: &name, AccessKeyId: key.AccessKeyId})
			left(err)
		}
	}
	policies, err := r.aws.iam.ListUserPolicies(ctx, &iam.ListUserPoliciesInput{UserName: &name})
	left(err)
	if err == nil {
		for _, policy := range policies.PolicyNames {
			_, err := r.aws.iam.DeleteUserPolicy(ctx, &iam.DeleteUserPolicyInput{UserName: &name, PolicyName: &policy})
			left(err)
		}
	}
	_, err = r.aws.iam.DeleteUser(ctx, &iam.DeleteUserInput{UserName: &name})
	left(err)
}

func (r run) putPolicy(t *testing.T, user, name, document string) {
	t.Helper()
	input := &iam.PutUserPolicyInput{UserName: aws.String(path.Base(user)), PolicyName: &name, PolicyDocument: &document}
	if _, err := r.aws.iam.PutUserPolicy(t.Context(), input); err != nil {
		t.Fatal(failed(err, "giving %s a policy", user))
	}
}

// within waits for IAM, which takes a while to show a change everywhere, and logs how long it took.
func (r run) within(t *testing.T, what string, check func() error) {
	t.Helper()
	for start := time.Now(); ; time.Sleep(time.Second) {
		err := check()
		if err == nil {
			t.Logf("%s after %s", what, time.Since(start).Round(time.Millisecond))
			return
		}
		if time.Since(start) > r.patience {
			t.Fatalf("not within %s: %s: %v", r.patience, what, err)
		}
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

// refused is how AWS, or its fake, refuses a call.
type refused struct {
	status int
	aws    string
	// beside says whether the message is one the driver takes for a CNAME beside another set.
	beside bool
}

func refusalOf(err error) (refused, string) {
	var answer smithy.APIError
	var response *awshttp.ResponseError
	if !errors.As(err, &answer) {
		return refused{}, fmt.Sprint(err)
	}
	got := refused{aws: answer.ErrorCode(), beside: strings.Contains(reason(answer), besideCNAME)}
	if errors.As(err, &response) {
		got.status = response.HTTPStatusCode()
	}
	return got, reason(answer)
}

// compareErrors holds the fake to what AWS answers.
func (r run) compareErrors(t *testing.T, zone, user string) {
	c := newCloud(zone)
	c.addUser(user)
	opened, err := c.driver().Open(t.Context(), nil, account().GetCredentials())
	if err != nil {
		t.Fatal(err)
	}
	fake, real := probe(t, opened.(*provider), zone, user), probe(t, r.aws, zone, user)
	for _, name := range slices.Sorted(maps.Keys(real)) {
		got, message := refusalOf(real[name])
		want, _ := refusalOf(fake[name])
		t.Logf("%s: AWS answers %d %s", name, got.status, message)
		if got != want {
			t.Errorf("%s: AWS answers %+v, and its fake %+v", name, got, want)
		}
	}
}

// probe makes the calls the driver counts on AWS to refuse, in a zone with nothing in it.
func probe(t *testing.T, p *provider, zone, user string) map[string]error {
	t.Helper()
	ctx := t.Context()
	found, err := p.find(ctx, zone)
	if err != nil {
		t.Fatal(err)
	}
	set := func(name, kind string, ttl int64, value string) types.ResourceRecordSet {
		return types.ResourceRecordSet{Name: aws.String(name + "." + zone), Type: types.RRType(kind), TTL: &ttl, ResourceRecords: []types.ResourceRecord{{Value: &value}}}
	}
	change := func(action types.ChangeAction, set types.ResourceRecordSet) error {
		var b batch
		b.add(action, set)
		return p.send(ctx, found, b)
	}
	held := set("probe", "A", 60, "192.0.2.1")
	if err := change(types.ChangeActionCreate, held); err != nil {
		t.Fatal(failed(err, "making a set"))
	}
	alias := set("alias", "CNAME", 60, "target.example.com")
	if err := change(types.ChangeActionCreate, alias); err != nil {
		t.Fatal(failed(err, "making a CNAME"))
	}
	sets, err := p.list(ctx, zone, found)
	if err != nil {
		t.Fatal(err)
	}
	own := sets[slices.IndexFunc(sets, func(set types.ResourceRecordSet) bool {
		return set.Type == types.RRTypeNs && plainName(aws.ToString(set.Name)) == zone
	})]
	missing := hostedZone{id: "Z00000000000000000000"}
	_, missingZone := p.dns.GetHostedZone(ctx, &route53.GetHostedZoneInput{Id: &missing.id})
	_, missingSets := p.dns.ListResourceRecordSets(ctx, &route53.ListResourceRecordSetsInput{HostedZoneId: &missing.id})
	_, notEmpty := p.dns.DeleteHostedZone(ctx, &route53.DeleteHostedZoneInput{Id: &found.id})
	name := path.Base(user)
	_, missingPolicy := p.iam.GetUserPolicy(ctx, &iam.GetUserPolicyInput{UserName: &name, PolicyName: aws.String("missing")})
	_, unmade := p.iam.DeleteUserPolicy(ctx, &iam.DeleteUserPolicyInput{UserName: &name, PolicyName: aws.String("missing")})
	long := policyDocument("aws", hostedZone{id: strings.Repeat("Z", 2048)})
	_, tooLong := p.iam.PutUserPolicy(ctx, &iam.PutUserPolicyInput{UserName: &name, PolicyName: aws.String("long"), PolicyDocument: &long})
	answers := map[string]error{
		"reading a missing zone":               missingZone,
		"listing a missing zone":               missingSets,
		"deleting a zone that holds a set":     notEmpty,
		"reading a missing policy":             missingPolicy,
		"deleting a missing policy":            unmade,
		"a policy past the limit":              tooLong,
		"making a set that exists":             change(types.ChangeActionCreate, held),
		"deleting a set with another value":    change(types.ChangeActionDelete, set("probe", "A", 60, "192.0.2.9")),
		"deleting a set with another TTL":      change(types.ChangeActionDelete, set("probe", "A", 61, "192.0.2.1")),
		"deleting a missing set":               change(types.ChangeActionDelete, set("missing", "A", 60, "192.0.2.1")),
		"making a CNAME beside another set":    change(types.ChangeActionCreate, set("probe", "CNAME", 60, "target.example.com")),
		"making a set beside a CNAME":          change(types.ChangeActionCreate, set("alias", "A", 60, "192.0.2.1")),
		"deleting the zone's own NS":           change(types.ChangeActionDelete, own),
		"making a text past the limit":         change(types.ChangeActionCreate, set("long", "TXT", 60, quote(strings.Repeat("x", 4001)))),
		"making a zone with a reference twice": referenceTwice(t, p, "probe."+zone),
	}
	for _, set := range []types.ResourceRecordSet{held, alias} {
		if err := change(types.ChangeActionDelete, set); err != nil {
			t.Error(failed(err, "deleting the set"))
		}
	}
	return answers
}

// referenceTwice gives the answer to a second zone with a first one's reference, and logs the answer to one once the
// first is deleted. It also checks what zone-ensure counts on: the list shows a zone, with its reference, as soon as it is
// made, and no longer once it is deleted.
func referenceTwice(t *testing.T, p *provider, zone string) error {
	t.Helper()
	input := &route53.CreateHostedZoneInput{Name: &zone, CallerReference: aws.String(rand.Text())}
	first, err := p.dns.CreateHostedZone(t.Context(), input)
	if err != nil {
		t.Fatal(failed(err, "making the zone %s", zone))
	}
	if listed, err := p.named(t.Context(), zone); err != nil || len(listed) != 1 || listed[0].reference != *input.CallerReference {
		t.Errorf("a new zone is listed as %v, %v, want its reference %s", listed, err, *input.CallerReference)
	}
	_, twice := p.dns.CreateHostedZone(t.Context(), input)
	if _, err := p.dns.DeleteHostedZone(t.Context(), &route53.DeleteHostedZoneInput{Id: first.HostedZone.Id}); err != nil {
		t.Error(failed(err, "deleting the zone %s", zone))
	}
	if listed, err := p.named(t.Context(), zone); err != nil || len(listed) != 0 {
		t.Errorf("a deleted zone is listed as %v, %v", listed, err)
	}
	_, again := p.dns.CreateHostedZone(t.Context(), input)
	t.Logf("making a zone with a deleted zone's reference: %v", cmp.Or(failed(again, "refused"), errors.New("it is made")))
	return twice
}

const (
	digest1   = "C8761BA5DEFC26AC7B78E076D7C47FA9F86B9FBA"
	digest256 = "D4B7D520E7BB5F0F67674A0CCEB1E3E0614B93C4F9E99B8383F6A1E4469DA50A"
)

// proven are the types whose values the conformance test writes, and SOA, which is Route 53's own.
var proven = []types.RRType{"A", "AAAA", "CAA", "CNAME", "MX", "NS", "PTR", "SOA", "SRV", "TXT"}

// samples are values of the other types, in spellings that a provider may rewrite.
var samples = map[types.RRType][]string{
	"DS":    {"31523 8 1 " + digest1, "31523 13 2 " + strings.ToLower(digest256)},
	"HTTPS": {`1 . alpn="h2,h3"`, "1 . alpn=h2,h3", "2 Svc.Example.net. port=8443 ipv6hint=2001:DB8:0::1 alpn=h3", "0 svc.example.net"},
	"NAPTR": {`100 10 "S" "SIP+D2U" "" _SIP._udp.Example.net`, `100 010 "u" "E2U+sip" "!^(.*)$!sip:Info@example.com!" .`},
	"SPF":   {`"v=spf1 -all"`},
	"SSHFP": {"1 1 " + digest1, "4 2 " + strings.ToLower(digest256)},
	"SVCB":  {`1 Svc.Example.net. port="853" alpn="dot"`, "1 svc.example.net alpn=dot"},
	"TLSA":  {"3 1 1 " + digest256, "2 0 1 " + strings.ToLower(digest256)},
}

// everyType makes a set of each type the conformance test leaves out, and deletes it, sending each batch twice.
func (r run) everyType(t *testing.T, zone string) {
	apply := func(changes ...*adiv1.Change) error {
		_, err := r.driver.RecordsApply(t.Context(), &adiv1.RecordsApplyRequest{Provider: r.account, Zone: zone, Changes: changes})
		return err
	}
	found, err := r.aws.find(t.Context(), zone)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range types.RRType("").Values() {
		if slices.Contains(proven, kind) {
			continue
		}
		if len(samples[kind]) == 0 {
			t.Errorf("no sample of the type %s", kind)
		}
		for i, value := range samples[kind] {
			t.Run(fmt.Sprintf("%s %d", kind, i+1), func(t *testing.T) {
				set := &adiv1.RecordSet{Name: fmt.Sprintf("%s-%d.%s", strings.ToLower(string(kind)), i+1, zone), Type: string(kind), Ttl: 60, Values: []string{value}}
				creates, deletes := []*adiv1.Change{create(set)}, []*adiv1.Change{remove(set)}
				if kind == types.RRTypeDs {
					// A DS set stands beside the delegation it is for.
					delegation := &adiv1.RecordSet{Name: set.Name, Type: "NS", Ttl: 60, Values: []string{"ns.example.net"}}
					creates, deletes = append(creates, create(delegation)), append(deletes, remove(delegation))
				}
				if err := apply(creates...); err != nil {
					t.Fatalf("making %q: %v", value, err)
				}
				listed, err := r.aws.list(t.Context(), zone, found)
				if err != nil {
					t.Fatal(err)
				}
				for _, raw := range listed {
					if raw.Type == kind && plainName(aws.ToString(raw.Name)) == set.Name {
						t.Logf("%s is at Route 53 as %s", value, aws.ToString(raw.ResourceRecords[0].Value))
					}
				}
				for _, again := range []struct {
					what    string
					changes []*adiv1.Change
				}{{"making it again", creates}, {"deleting it", deletes}, {"deleting it again", deletes}} {
					if err := apply(again.changes...); err != nil {
						t.Errorf("%s: %v", again.what, err)
					}
				}
			})
		}
	}
}

// singleReads checks the way the driver reads sets in a large zone, which the test's small one does not need.
func (r run) singleReads(t *testing.T, name string) {
	set := func(label, kind, value string) *adiv1.RecordSet {
		return &adiv1.RecordSet{Name: label + "." + name, Type: kind, Ttl: 60, Values: []string{value}}
	}
	held := []*adiv1.RecordSet{set("*", "A", "192.0.2.1"), set("a", "A", "192.0.2.1"), set("a", "TXT", "a"), set("_acme-challenge.a", "TXT", "b"), set("*.b", "TXT", "c")}
	missing := []*adiv1.RecordSet{set("a", "AAAA", "2001:db8::1"), set("*.a", "A", "192.0.2.1"), set("zzz", "A", "192.0.2.1")}
	var creates, deletes, all []*adiv1.Change
	for _, set := range held {
		creates, deletes = append(creates, create(set)), append(deletes, remove(set))
	}
	for _, set := range append(held, missing...) {
		all = append(all, create(set))
	}
	if err := r.aws.Apply(t.Context(), name, creates); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := r.aws.Apply(t.Context(), name, deletes); err != nil {
			t.Error(err)
		}
	}()
	zone, err := r.aws.find(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	zone.sets = pageSize * (len(all) + 1)
	read, err := r.aws.read(t.Context(), name, zone, all)
	if err != nil {
		t.Fatal(err)
	}
	for _, set := range held {
		if got := read[keyOf(set)].set; !slices.Equal(got.GetValues(), set.GetValues()) {
			t.Errorf("%s %s: got %v, want %v", set.GetType(), set.GetName(), got.GetValues(), set.GetValues())
		}
	}
	for _, set := range missing {
		if got, found := read[keyOf(set)]; found {
			t.Errorf("got %v, which nothing made", got.set)
		}
	}
}

// write runs the driver with a writer's own access key, whose only right is the driver's grant.
func (r run) write(t *testing.T, d sdk.Driver, zone, writer string) {
	if _, err := r.driver.WriterGrant(t.Context(), &adiv1.WriterGrantRequest{Provider: r.account, Zone: zone, Principal: writer}); err != nil {
		t.Fatal(err)
	}
	key, err := r.aws.iam.CreateAccessKey(t.Context(), &iam.CreateAccessKeyInput{UserName: aws.String(path.Base(writer))})
	if err != nil {
		t.Fatal(failed(err, "making the writer's access key"))
	}
	account := &adiv1.Provider{Settings: r.account.GetSettings(), Credentials: map[string]string{
		"access_key_id": aws.ToString(key.AccessKey.AccessKeyId), "secret_access_key": aws.ToString(key.AccessKey.SecretAccessKey),
	}}
	own := adiv1.NewDriverClient(client.InProcess(d))
	set := &adiv1.RecordSet{Name: "written." + zone, Type: "TXT", Ttl: 60, Values: []string{"by the writer"}}
	change := func(zone string, change *adiv1.Change) error {
		_, err := own.RecordsApply(t.Context(), &adiv1.RecordsApplyRequest{Provider: account, Zone: zone, Changes: []*adiv1.Change{change}})
		return err
	}
	r.within(t, "the writer writes its zone", func() error { return change(zone, create(set)) })
	r.within(t, "the writer deletes what it wrote", func() error { return change(zone, remove(set)) })

	outside := &adiv1.RecordSet{Name: "written.other." + zone, Type: "TXT", Ttl: 60, Values: []string{"by the writer"}}
	wantError(t, change("other."+zone, create(outside)), sdk.PermissionDenied, false, "AccessDenied")
	_, err = own.ZoneEnsure(t.Context(), &adiv1.ZoneEnsureRequest{Provider: account, Zone: "new." + zone})
	wantError(t, err, sdk.PermissionDenied, false, "AccessDenied")
}
