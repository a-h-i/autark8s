// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cloudflare

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/adi/sdk/client"
	"github.com/a-h-i/autark8s/adi/sdk/conformance"
)

// TestLive runs the conformance test on a test zone at Cloudflare, logs what each operation takes, and compares
// Cloudflare's refusals with the fake's. It runs only with ADI_CLOUDFLARE_LIVE=1, on the Free zone ADI_CLOUDFLARE_ZONE
// with the token CLOUDFLARE_API_TOKEN. It deletes the records of earlier runs, so only one may run at a time.
func TestLive(t *testing.T) {
	if os.Getenv("ADI_CLOUDFLARE_LIVE") != "1" {
		t.Skip("ADI_CLOUDFLARE_LIVE is not 1")
	}
	variable := func(name string) string {
		value := os.Getenv(name)
		if value == "" {
			t.Fatalf("%s is not set", name)
		}
		return value
	}
	live(t, http.DefaultTransport, variable("CLOUDFLARE_API_TOKEN"), variable("ADI_CLOUDFLARE_ZONE"))
}

// TestLiveOnTheFake keeps the live test itself working, and its clean-up with it.
func TestLiveOnTheFake(t *testing.T) {
	c := newCloud(testZone)
	c.put(fakeRecord{Name: "adi-conformance-old." + testZone, Type: "A", Content: "192.0.2.1"})
	c.put(fakeRecord{Name: testZone, Type: "TXT", Content: `"adi-conformance"`})
	kept := []*fakeRecord{
		c.put(fakeRecord{Name: testZone, Type: "A", Content: "192.0.2.1"}),
		c.put(fakeRecord{Name: "www." + testZone, Type: "A", Content: "192.0.2.1"}),
	}
	t.Run("live", func(t *testing.T) { live(t, c, goodToken, testZone) })
	var left []string
	for _, r := range c.zones[0].records {
		left = append(left, r.ID)
	}
	if want := []string{kept[0].ID, kept[1].ID}; !slices.Equal(left, want) {
		t.Errorf("the run leaves the records %v, want %v", left, want)
	}
}

func TestFillWaitsOutLaggedQuota(t *testing.T) {
	t.Run("recovers after transient quota refusals", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := newCloud(testZone)
			refused := 0
			c.refuse = func(r *http.Request) *http.Response {
				if r.Method == http.MethodPost && refused < 3 {
					refused++
					return refuseWith(http.StatusBadRequest, zoneFull, "Record quota exceeded.")
				}
				return nil
			}
			p, start := openProvider(t, driver("live", c), goodToken), time.Now()
			got := fill(t, c, p, zone{ID: c.zones[0].id, Name: testZone})
			if took := time.Since(start); refused != 3 || took != 3*time.Second {
				t.Errorf("saw %d refusals in %s, want 3 in 3s", refused, took)
			}
			if got["a full zone"].code != sdk.Internal {
				t.Errorf("got %+v, want internal", got["a full zone"])
			}
		})
	})

	for name, tc := range map[string]struct {
		answer    func() (*http.Response, error)
		wantCalls int
		wantTook  time.Duration
		wantCode  int
	}{
		"gives up when the zone stays full": {
			answer: func() (*http.Response, error) {
				return refuseWith(http.StatusBadRequest, zoneFull, "Record quota exceeded."), nil
			},
			wantCalls: 61,
			wantTook:  quotaWait,
			wantCode:  zoneFull,
		},
		"does not wait out another refusal": {
			answer: func() (*http.Response, error) {
				return refuseWith(http.StatusBadRequest, identicalRecord, "An identical record already exists."), nil
			},
			wantCalls: 1,
			wantCode:  identicalRecord,
		},
		"does not wait out a lost call": {
			answer:    func() (*http.Response, error) { return nil, errors.New("connection reset") },
			wantCalls: 1,
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				calls := 0
				tpt := transport(func(*http.Request) (*http.Response, error) {
					calls++
					return tc.answer()
				})
				p, start := openProvider(t, driver("live", tpt), goodToken), time.Now()
				err := sendUntilRoom(t.Context(), p, zone{ID: "z", Name: testZone}, batch{Posts: addresses(zone{Name: testZone}, "fill", 1)})
				if err == nil {
					t.Fatal("got nil, want an error")
				}
				if took := time.Since(start); calls != tc.wantCalls || took != tc.wantTook {
					t.Errorf("made %d calls in %s, want %d in %s", calls, took, tc.wantCalls, tc.wantTook)
				}
				var refused *refusal
				if tc.wantCode != 0 && (!errors.As(err, &refused) || !refused.has(tc.wantCode)) {
					t.Errorf("got %v, want Cloudflare code %d", err, tc.wantCode)
				}
				if tc.wantCode == 0 && !strings.Contains(err.Error(), "connection reset") {
					t.Errorf("got %v, want connection reset", err)
				}
			})
		})
	}
}

func live(t *testing.T, transport http.RoundTripper, token, name string) {
	d := driver("live", transport)
	p := openProvider(t, d, token)
	z, err := p.api.find(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	conn := &stopwatch{ClientConnInterface: client.InProcess(d), took: map[string][]time.Duration{}}
	t.Cleanup(func() { conn.report(t) })
	before := others(t, p, z)
	sweep(t, p, z)
	t.Cleanup(func() {
		sweep(t, p, z)
		if after := others(t, p, z); !reflect.DeepEqual(after, before) {
			t.Errorf("the run changed records that are not its own: %d before, %d after", len(before), len(after))
		}
	})
	if apex := find(t, adiv1.NewDriverClient(conn), token, name, &adiv1.RecordSet{Name: name, Type: "TXT"}); apex != nil {
		t.Fatalf("%s has a TXT record of its own, which the conformance test would delete: the live test needs a zone without one", name)
	}

	t.Run("refusals", func(t *testing.T) { compareRefusals(t, transport, p, z, probe) })
	t.Run("texts", func(t *testing.T) { texts(t, conn, token, name) })
	t.Run("a proxied record", func(t *testing.T) { proxied(t, p, conn, token, z) })
	t.Run("the names of ownership records", func(t *testing.T) { ownershipNames(t, conn, account(token), name) })
	t.Run("conformance", func(t *testing.T) {
		conformance.Run(t, conformance.Setup{Driver: conn, Provider: account(token), Zone: name})
	})
	// The full zone comes last: Cloudflare goes on refusing records for some seconds after it is emptied.
	t.Run("a full zone", func(t *testing.T) { compareRefusals(t, transport, p, z, fill) })
}

func openProvider(t *testing.T, d sdk.Driver, token string) *provider {
	t.Helper()
	opened, err := d.Open(t.Context(), nil, account(token).GetCredentials())
	if err != nil {
		t.Fatal(err)
	}
	return opened.(*provider)
}

// isTests says whether a live run makes a record such as this one.
func isTests(r record, zone string) bool {
	if r.Name == zone {
		text, _ := unquote(r.Content)
		return r.Type == "TXT" && text == "adi-conformance"
	}
	label := strings.TrimSuffix(r.Name, "."+zone)
	ours := slices.ContainsFunc(strings.Split(label, "."), func(part string) bool { return strings.HasPrefix(part, "adi-") })
	return ours || slices.Contains([]string{"_a-owner", "_aaaa-owner", "_a-owner._wildcard"}, label)
}

// others gives the records that live runs don't make, by their id.
func others(t *testing.T, p *provider, z zone) map[string]record {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	records, err := p.api.list(ctx, z)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]record{}
	for _, r := range records {
		if !isTests(r, z.Name) {
			found[r.ID] = r
		}
	}
	return found
}

// sweep deletes the records that live runs make. It works after a failed test too, whose context has ended.
func sweep(t *testing.T, p *provider, z zone) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	records, err := p.api.list(ctx, z)
	if err != nil {
		t.Fatal(err)
	}
	var left []deletion
	for _, r := range records {
		if isTests(r, z.Name) {
			left = append(left, deletion{r.ID})
		}
	}
	for part := range slices.Chunk(left, sdk.MaxChanges) {
		if err := p.api.send(ctx, z, batch{Deletes: part}); err != nil {
			t.Errorf("records whose names hold adi- are left, delete them by hand: %v", err)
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

// answered is how the driver takes a refusal.
type answered struct {
	code   sdk.Code
	advice string
	said   string
}

func answerOf(err error) answered {
	var refused *refusal
	if errors.As(err, &refused) {
		return answered{refused.code(), refused.advice(), fmt.Sprintf("HTTP %d, %v", refused.status, refused)}
	}
	return answered{said: fmt.Sprint(err)}
}

// probing makes calls that are refused, and gives the answers by what each call is.
type probing func(t *testing.T, transport http.RoundTripper, p *provider, z zone) map[string]answered

// compareRefusals holds the fake to what Cloudflare answers.
func compareRefusals(t *testing.T, transport http.RoundTripper, p *provider, z zone, ask probing) {
	c := newCloud(z.Name)
	fake := ask(t, c, openProvider(t, driver("live", c), goodToken), zone{ID: c.zones[0].id, Name: z.Name})
	real := ask(t, transport, p, z)
	for _, name := range slices.Sorted(maps.Keys(real)) {
		got, want := real[name], fake[name]
		t.Logf("%s: taken as %q: %s", name, got.code, got.said)
		if got.code != want.code || got.advice != want.advice {
			t.Errorf("%s: Cloudflare's answer is taken as %+v, and its fake's as %+v", name, got, want)
		}
	}
}

// address is a record to make.
func address(z zone, label string) post {
	return post{Name: label + "." + z.Name, Type: "A", TTL: 300, content: content{Content: "192.0.2.1"}}
}

// addresses are count records to make, each with a name of its own.
func addresses(z zone, label string, count int) []post {
	var posts []post
	for i := range count {
		posts = append(posts, address(z, fmt.Sprintf("adi-%s-%d", label, i)))
	}
	return posts
}

// probe makes the calls the driver counts on Cloudflare to refuse.
func probe(t *testing.T, transport http.RoundTripper, p *provider, z zone) map[string]answered {
	t.Helper()
	alias := post{Name: "adi-probe." + z.Name, Type: "CNAME", TTL: 300, content: content{Content: "target.example.com"}}
	otherAlias := alias
	otherAlias.Name = "adi-alias." + z.Name
	short := address(z, "adi-short")
	short.TTL = 20
	missing := strings.Repeat("0", 32)
	if err := p.api.send(t.Context(), z, batch{Posts: []post{address(z, "adi-probe"), otherAlias}}); err != nil {
		t.Fatal(err)
	}
	answers := map[string]answered{}
	for name, b := range map[string]batch{
		"a delete of a missing record":     {Deletes: []deletion{{missing}}},
		"a patch of a missing record":      {Patches: []patch{{ID: missing, TTL: 600}}},
		"a record that is there":           {Posts: []post{address(z, "adi-probe")}},
		"a CNAME beside an A":              {Posts: []post{alias}},
		"an A beside a CNAME":              {Posts: []post{address(z, "adi-alias")}},
		"a TTL below the least":            {Posts: []post{short}},
		"a failure after a record is made": {Posts: []post{address(z, "adi-half"), address(z, "adi-probe")}},
	} {
		answers[name] = answerOf(p.api.send(t.Context(), z, b))
	}
	records, err := p.api.list(t.Context(), z)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range records {
		if strings.HasPrefix(r.Name, "adi-half") {
			t.Error("a failed batch made a record")
		}
	}
	answers["a batch over the limit"] = answerOf(p.api.send(t.Context(), z, batch{Posts: addresses(z, "over", batchLimit+1)}))

	unknown := strings.Repeat("a", 40)
	_, err = openProvider(t, driver("live", transport), unknown).api.call(t.Context(), http.MethodGet, "/zones?name="+z.Name, nil, nil)
	answers["an unknown token"] = answerOf(err)
	return answers
}

// quotaWait is how long fill waits for Cloudflare to stop counting deleted records.
const quotaWait = time.Minute

// sendUntilRoom sends a batch, waiting out zoneFull up to quotaWait while Cloudflare's count catches up with deletes.
func sendUntilRoom(ctx context.Context, p *provider, z zone, b batch) error {
	start := time.Now()
	for {
		err := p.api.send(ctx, z, b)
		var refused *refusal
		if err == nil || !errors.As(err, &refused) || !refused.has(zoneFull) || time.Since(start)+time.Second > quotaWait {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(time.Second):
		}
	}
}

// fill takes a zone over its quota, then adds a record a second until Cloudflare refuses one, as it counts late.
func fill(t *testing.T, _ http.RoundTripper, p *provider, z zone) map[string]answered {
	t.Helper()
	if err := sendUntilRoom(t.Context(), p, z, batch{Posts: addresses(z, "fill", quota-50)}); err != nil {
		t.Fatalf("filling the zone: %v", err)
	}
	pages(t, p, z)
	err := p.api.send(t.Context(), z, batch{Posts: addresses(z, "full", 51)})
	start := time.Now()
	for _, one := range addresses(z, "more", 60) {
		if err != nil {
			break
		}
		time.Sleep(time.Second)
		err = p.api.send(t.Context(), z, batch{Posts: []post{one}})
	}
	var usage struct {
		Quota *int `json:"record_quota"`
		Usage int  `json:"record_usage"`
	}
	if _, err := p.api.call(t.Context(), http.MethodGet, "/zones/"+z.ID+"/dns_records/usage", nil, &usage); err != nil {
		t.Errorf("reading the usage: %v", err)
	}
	quota := "none"
	if usage.Quota != nil {
		quota = strconv.Itoa(*usage.Quota)
	}
	t.Logf("%s after the zone went over: Cloudflare counts %d records, and its quota is %s", time.Since(start).Round(time.Second), usage.Usage, quota)
	return map[string]answered{"a full zone": answerOf(err)}
}

// pages compares a list read in small pages with the same list in one.
func pages(t *testing.T, p *provider, z zone) {
	t.Helper()
	small := *p
	small.api.page = 50
	ids := func(p *provider) []string {
		records, err := p.api.list(t.Context(), z)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, r := range records {
			ids = append(ids, r.ID)
		}
		slices.Sort(ids)
		return ids
	}
	whole, paged := ids(p), ids(&small)
	t.Logf("the zone holds %d records, and %d in pages of 50", len(whole), len(paged))
	if !slices.Equal(whole, paged) {
		t.Error("the pages don't hold the same records")
	}
}

// texts writes TXT values that need an escape or a split, and one that replaces another.
func texts(t *testing.T, conn grpc.ClientConnInterface, token, zone string) {
	d := adiv1.NewDriverClient(conn)
	first := &adiv1.RecordSet{Name: "adi-texts." + zone, Type: "TXT", Ttl: 60, Values: []string{"grüße", "a\ttab", `\195 "`, strings.Repeat("x", 255), strings.Repeat("y", 256) + " z", strings.Repeat(`"`, 300)}}
	second := &adiv1.RecordSet{Name: first.GetName(), Type: "TXT", Ttl: 120, Values: []string{"grüße", "another"}}
	for _, step := range []struct {
		change *adiv1.Change
		want   *adiv1.RecordSet
	}{{create(first), first}, {update(first, second), second}} {
		if _, err := d.RecordsApply(t.Context(), &adiv1.RecordsApplyRequest{Provider: account(token), Zone: zone, Changes: []*adiv1.Change{step.change}}); err != nil {
			t.Fatal(err)
		}
		want := proto.CloneOf(step.want)
		slices.Sort(want.Values)
		wantSet(t, find(t, d, token, zone, want), want)
	}
}

// proxied updates a record that a person proxied and commented, and looks that it stays so.
func proxied(t *testing.T, p *provider, conn grpc.ClientConnInterface, token string, z zone) {
	type commented struct {
		post
		Comment string `json:"comment"`
	}
	name := "adi-proxied." + z.Name
	made := commented{post{Name: name, Type: "A", TTL: auto, Proxied: true, content: content{Content: "192.0.2.1"}}, "a person's"}
	if _, err := p.api.call(t.Context(), http.MethodPost, "/zones/"+z.ID+"/dns_records/batch", map[string]any{"posts": []commented{made}}, nil); err != nil {
		t.Fatal(err)
	}
	d := adiv1.NewDriverClient(conn)
	from := &adiv1.RecordSet{Name: name, Type: "A", Ttl: 300, Values: []string{"192.0.2.1"}}
	to := &adiv1.RecordSet{Name: name, Type: "A", Ttl: 300, Values: []string{"192.0.2.2", "192.0.2.3"}}
	wantSet(t, find(t, d, token, z.Name, from), from)
	if _, err := d.RecordsApply(t.Context(), &adiv1.RecordsApplyRequest{Provider: account(token), Zone: z.Name, Changes: []*adiv1.Change{update(from, to)}}); err != nil {
		t.Fatal(err)
	}
	wantSet(t, find(t, d, token, z.Name, to), to)
	var held []struct {
		Name    string `json:"name"`
		Proxied bool   `json:"proxied"`
		Comment string `json:"comment"`
	}
	if _, err := p.api.call(t.Context(), http.MethodGet, "/zones/"+z.ID+"/dns_records?per_page=5000&page=1", nil, &held); err != nil {
		t.Fatal(err)
	}
	comments := 0
	for _, r := range held {
		if r.Name != name {
			continue
		}
		if !r.Proxied {
			t.Error("a record is no longer proxied")
		}
		if r.Comment == "a person's" {
			comments++
		}
	}
	if comments != 1 {
		t.Errorf("%d records have the comment, want the one that had it", comments)
	}
}

func find(t *testing.T, d adiv1.DriverClient, token, zone string, like *adiv1.RecordSet) *adiv1.RecordSet {
	t.Helper()
	response, err := d.RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: account(token), Zone: zone})
	if err != nil {
		t.Fatal(err)
	}
	for _, set := range response.GetRecords() {
		if set.GetName() == like.GetName() && set.GetType() == like.GetType() {
			return set
		}
	}
	return nil
}
