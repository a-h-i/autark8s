// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/release"
)

type auctionCancellation struct {
	t        *testing.T
	cancel   context.CancelFunc
	requests atomic.Int32
	canceled atomic.Bool
}

func (f *auctionCancellation) RoundTrip(r *http.Request) (*http.Response, error) {
	if f.requests.Add(1) != 1 {
		f.t.Error("retried after cancellation")
		return nil, context.Canceled
	}
	if r.Method != "GET" || r.URL.String() != "https://www.hetzner.com/_resources/app/data/app/live_data_sb.json" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
		f.t.Error("expected anonymous auction feed GET")
	}
	for key, want := range map[string]string{"User-Agent": "hetzner-auction-watch", "Cache-Control": "no-cache"} {
		if got := r.Header.Values(key); len(got) != 1 || got[0] != want {
			f.t.Errorf("expected %s %q, got %q", key, want, got)
		}
	}
	if err := r.Context().Err(); err != nil {
		f.t.Errorf("request already stopped: %v", err)
	}
	f.cancel()
	select {
	case <-r.Context().Done():
		f.canceled.Store(errors.Is(r.Context().Err(), context.Canceled))
		return nil, r.Context().Err()
	case <-time.After(5 * time.Second):
		f.t.Error("command cancellation did not reach feed request")
		return nil, context.DeadlineExceeded
	}
}

func TestAuctionContinuousCancellation(t *testing.T) {
	a := newAuction(t, strings.Replace(auctionConfig, "userscript", "none", 1))
	writeFile(t, "pages", "")
	writeFile(t, "sounds", "")
	direct, err := os.Create("direct-output")
	if err != nil {
		t.Fatal(err)
	}
	stdout, stderr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = direct, direct
	defer func() { os.Stdout, os.Stderr = stdout, stderr; direct.Close() }()
	var out bytes.Buffer
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f := &auctionCancellation{t: t, cancel: cancel}
	http.DefaultTransport = f
	cmd := NewWith("test", func(string) release.Verifier { return fakeVerifier{} })
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"hetzner", "auction", "watch"})
	err = cmd.ExecuteContext(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("watch returned %q, want context cancellation", fmt.Sprint(err))
	}
	if got := f.requests.Load(); got != 1 || !f.canceled.Load() {
		t.Errorf("expected one canceled request, got %d requests, canceled=%t", got, f.canceled.Load())
	}
	output := out.String() + auctionRead(t, "direct-output")
	a.bells = strings.Count(output, "\a")
	a.effects(0)
	if strings.Contains(output, "HIT") {
		t.Errorf("unexpected alert in %q", output)
	}
	if b, err := os.ReadFile(a.state + "sightings.jsonl"); len(b) > 0 || err != nil && !os.IsNotExist(err) {
		t.Errorf("unexpected sightings after cancellation (%d bytes, %v)", len(b), err)
	}
}

func TestAuctionExplicitOrderIgnoresConfigFlag(t *testing.T) {
	a := newAuction(t, "")
	out := a.execute("", 0, "watch", "--open-order", "3114532", "--config", "missing.toml")
	auctionContains(t, out, "confirm", "Robot")
	a.effects(0, auctionPage+"#auction-watch-order=3114532")
	a.noState()
}
