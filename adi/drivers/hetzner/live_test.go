// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/adi/sdk/client"
	"github.com/a-h-i/autark8s/adi/sdk/conformance"
)

const owner = "autark8s.org/adi-live"

func TestLive(t *testing.T) {
	if os.Getenv("ADI_HETZNER_LIVE") != "1" {
		t.Skip("ADI_HETZNER_LIVE is not 1")
	}
	token, name := os.Getenv("HCLOUD_TOKEN"), os.Getenv("ADI_HETZNER_ZONE")
	if token == "" || name == "" {
		t.Fatal("set HCLOUD_TOKEN and ADI_HETZNER_ZONE")
	}
	live(t, http.DefaultTransport, token, name)
}

func clean(ctx context.Context, a api, name string) error {
	z, err := a.zone(ctx, name)
	if err != nil {
		if sdk.AsError(err).Code == sdk.NotFound {
			return nil
		}
		return err
	}
	if z.Labels[owner] != "hetzner" || z.Protection.Delete {
		return fmt.Errorf("refusing to delete %s without the test label or with deletion protection", name)
	}
	return a.change(ctx, mutation{"DELETE", fmt.Sprintf("/%d", z.ID), nil})
}

func open(t *testing.T, d sdk.Driver, token string) *provider {
	t.Helper()
	p, err := d.Open(t.Context(), nil, account(token).Credentials)
	if err != nil {
		t.Fatal(err)
	}
	return p.(*provider)
}

func live(t *testing.T, transport http.RoundTripper, token, name string) {
	d := driver("live", transport)
	p := open(t, d, token)
	ctx := t.Context()
	if err := clean(ctx, p.api, name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := clean(ctx, p.api, name); err != nil {
			t.Error(err)
		}
	})
	body := map[string]any{"name": name, "mode": "primary", "labels": map[string]string{owner: "hetzner"}}
	if err := p.api.change(ctx, mutation{"POST", "", body}); err != nil {
		t.Fatal(err)
	}
	z, err := p.api.zone(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	if z.Labels[owner] != "hetzner" {
		t.Fatal("new zone lacks test label")
	}
	conn := &stopwatch{ClientConnInterface: client.InProcess(d), took: map[string][]time.Duration{}}
	t.Cleanup(func() { conn.report(t) })
	t.Run("metadata", func(t *testing.T) {
		want := metadata(t, open(t, driver("fake", newCloud()), "fixture"), testZone)
		got := metadata(t, p, name)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Hetzner returned %+v, fake returned %+v", got, want)
		}
	})
	t.Run("ownership", func(t *testing.T) { ownershipNames(t, conn, account(token), name) })
	t.Run("conformance", func(t *testing.T) {
		conformance.Run(t, conformance.Setup{Driver: conn, Provider: account(token), Zone: name})
	})
}

type observation struct {
	Labels  map[string]string
	Records []record
	TTL     uint32
	Missing sdk.Code
}

func metadata(t *testing.T, p *provider, name string) observation {
	t.Helper()
	ctx := t.Context()
	z, err := p.api.zone(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	r := rrset{Name: "adi-probe", Type: "A", Labels: map[string]string{"purpose": "test"}, Records: []record{{"192.0.2.1", "keep"}, {"192.0.2.2", "remove"}}}
	if err := p.api.change(ctx, mutation{"POST", z.path(), r}); err != nil {
		t.Fatal(err)
	}
	before := &adiv1.RecordSet{Name: "adi-probe." + name, Type: "A", Ttl: z.TTL, Values: []string{"192.0.2.1", "192.0.2.2"}}
	after := &adiv1.RecordSet{Name: before.Name, Type: "A", Ttl: 120, Values: []string{"192.0.2.1", "192.0.2.3"}}
	if err := p.Apply(ctx, name, []*adiv1.Change{update(before, after)}); err != nil {
		t.Fatal(err)
	}
	var result struct{ RRSet rrset }
	if err := p.api.call(ctx, "GET", z.path()+"/adi-probe/A", nil, &result); err != nil {
		t.Fatal(err)
	}
	got := result.RRSet
	slices.SortFunc(got.Records, func(a, b record) int { return strings.Compare(a.Value, b.Value) })
	if got.TTL == nil {
		t.Fatal("missing explicit TTL")
	}
	err = p.api.call(ctx, "GET", z.path()+"/adi-missing/A", nil, &result)
	if err == nil {
		t.Fatal("missing record set was returned")
	}
	return observation{got.Labels, got.Records, *got.TTL, sdk.AsError(err).Code}
}

func TestLiveOnFake(t *testing.T) {
	c := newCloud()
	a := open(t, driver("fake", c), "fixture").api
	if err := clean(t.Context(), a, testZone); err == nil || !strings.Contains(err.Error(), "refusing") || c.absent {
		t.Fatalf("unlabelled zone cleanup: %v", err)
	}
	c.labels = map[string]string{owner: "hetzner"}
	t.Run("stale zone", func(t *testing.T) { live(t, c, "fixture", testZone) })
	if !c.absent {
		t.Fatal("test zone remains")
	}
}

func TestMetadata(t *testing.T) {
	got := metadata(t, open(t, driver("fake", newCloud()), "fixture"), testZone)
	want := observation{map[string]string{"purpose": "test"}, []record{{"192.0.2.1", "keep"}, {"192.0.2.3", ""}}, 120, sdk.NotFound}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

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
