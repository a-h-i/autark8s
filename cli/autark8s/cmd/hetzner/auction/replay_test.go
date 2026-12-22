// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package auction

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/hetzner/auction"
)

const replayDir = "../../../../internal/hetzner/auction/testdata/replay/"

type frame struct {
	Line, Status int
	File         string
	Time         time.Time
	Offset       int64  `json:"offset_us"`
	Stamp        string `json:"last_modified"`
}

type trace struct {
	Stdout, Stderr []string
	Events         [][]any
}

type replayTransport func(*http.Request) (*http.Response, error)

func (f replayTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func data(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func replay(t *testing.T, frames []frame, opts auction.Options, want trace) {
	t.Helper()
	var out, diagnostics bytes.Buffer
	r := auction.New(&out, &diagnostics, func(report auction.Report) { printReport(&out, report) })
	var events [][]any
	event := func(args ...any) { events = append(events, args) }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		for _, f := range frames {
			if req.URL.Path == "/"+f.File {
				w.Header().Set("Last-Modified", f.Stamp)
				w.WriteHeader(f.Status)
				b, err := os.ReadFile(replayDir + f.File)
				if err != nil {
					t.Error(err)
				}
				w.Write(b)
				return
			}
		}
		http.NotFound(w, req)
	}))
	defer server.Close()
	now := frames[0].Time.UTC()
	r.Now = func() time.Time { return now }
	calls := 0
	r.Client.Transport = replayTransport(func(req *http.Request) (*http.Response, error) {
		if calls >= len(frames) {
			t.Fatal("extra request")
		}
		f := frames[calls]
		calls++
		if !now.Equal(f.Time) {
			t.Fatalf("request %d at %v want %v", f.Line, now, f.Time)
		}
		event("feed", float64(f.Line))
		local, err := http.NewRequestWithContext(req.Context(), "GET", server.URL+"/"+f.File, nil)
		if err != nil {
			return nil, err
		}
		return server.Client().Transport.RoundTrip(local)
	})
	r.Wait = func(ctx context.Context, _ time.Duration) error {
		if calls == len(frames) {
			return context.Canceled
		}
		now = frames[0].Time.UTC().Add(time.Duration(frames[calls].Offset-frames[0].Offset) * time.Microsecond)
		return nil
	}
	r.Listen = func(network, addr string) (net.Listener, error) {
		if addr != "127.0.0.1:47615" {
			t.Fatal(addr)
		}
		event("listener-stub", float64(47615))
		return net.Listen("tcp", "127.0.0.1:0")
	}
	r.Open = func(_ context.Context, page string) error { event("browser", page); return nil }
	r.Play = func(_ context.Context, kind string, n int) error { event("sound", kind, float64(n)); return nil }
	opts.Config = replayDir + "replay.toml"
	err := r.Run(t.Context(), opts)
	var expected error
	if !opts.List && !opts.Once {
		expected = context.Canceled
	}
	if !errors.Is(err, expected) || calls != len(frames) {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
	if got := strings.TrimSuffix(out.String(), "\n"); got != strings.Join(want.Stdout, "\n") {
		t.Errorf("stdout got %q want %q", got, want.Stdout)
	}
	if diagnostics.String() != strings.Join(want.Stderr, "\n") {
		t.Errorf("stderr %q", diagnostics.String())
	}
	if !reflect.DeepEqual(events, want.Events) {
		t.Errorf("events %v want %v", events, want.Events)
	}
}

func TestRecordedSequence(t *testing.T) {
	var sequence struct{ Frames []frame }
	var baseline struct {
		Run, Restart trace
		Once         []trace
		Records      []map[string]any
		Log          []string
	}
	if err := json.Unmarshal(data(t, replayDir+"sequence.json"), &sequence); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data(t, replayDir+"python.json"), &baseline); err != nil {
		t.Fatal(err)
	}
	frames := sequence.Frames
	if len(frames) != 7 || len(baseline.Once) != 7 || len(baseline.Records) != 7 {
		t.Fatal("incomplete replay")
	}
	for i, f := range frames {
		if f.Line != 53+i || f.Status != 200 || f.Offset != f.Time.Sub(frames[0].Time).Microseconds() {
			t.Fatal(f)
		}
	}
	for _, i := range []int{0, 4} {
		if !bytes.Equal(data(t, replayDir+frames[i].File), data(t, replayDir+frames[i+1].File)) {
			t.Fatal("missing repeated frame")
		}
	}
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", root)
	dir := filepath.Join(root, "hetzner-auction-watch")
	replay(t, frames, auction.Options{}, baseline.Run)
	log := strings.Split(strings.TrimSpace(string(data(t, filepath.Join(dir, "watch.log")))), "\n")
	if !slices.Equal(log, baseline.Log) {
		t.Errorf("log %q want %q", log, baseline.Log)
	}
	history := func() []byte { return data(t, filepath.Join(dir, "sightings.jsonl")) }
	raw := history()
	var got []map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
		var record map[string]any
		if err := json.Unmarshal(line, &record); err != nil {
			t.Fatal(err)
		}
		got = append(got, record)
	}
	if !reflect.DeepEqual(got, baseline.Records) {
		t.Errorf("records %v want %v", got, baseline.Records)
	}
	replay(t, frames[6:], auction.Options{}, baseline.Restart)
	if !bytes.Equal(raw, history()) {
		t.Error("restart changed history")
	}
	for i, f := range frames {
		t.Run(fmt.Sprint(f.Line), func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			replay(t, frames[i:i+1], auction.Options{List: true}, listTrace(f.Line))
			replay(t, frames[i:i+1], auction.Options{Once: true}, baseline.Once[i])
		})
	}
}

func listTrace(line int) trace {
	result := trace{Events: [][]any{{"feed", float64(line)}}}
	if line <= 56 {
		result.Stdout = append(result.Stdout, "NEW CPU Intel Xeon E3-1271V3, no PassMark scores (add them to [passmark] in the config): #3137672 32 GB, FSN1-DC14, 139.70 EUR/month")
	}
	i5 := "132.70 EUR/month: big memory 196%, fast cores 78%"
	if line >= 55 {
		i5 = "131.70 EUR/month: big memory 197%, fast cores 79%"
	}
	first := "3132443"
	i7 := "86.70 EUR/month: big memory 100%, fast cores 80%"
	if line >= 56 && line < 59 {
		i7 = "85.70 EUR/month: big memory 101%, fast cores 81%"
	}
	if line == 59 {
		first = "3132539"
	}
	result.Stdout = append(result.Stdout,
		"  #3136349 Intel Core i5-12500 64 GB DDR4, FSN1-DC3, "+i5,
		"  #"+first+" Intel Core i7-6700 32 GB DDR4, FSN1-DC8, "+i7,
		"  #3133473 Intel Core i7-6700 32 GB DDR4, FSN1-DC8, 86.70 EUR/month: big memory 100%, fast cores 80%")
	return result
}
