// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package auction

import (
	"bytes"
	"context"

	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type simulation struct {
	*Runner
	now              time.Time
	start            time.Time
	dir              string
	out, diagnostics bytes.Buffer
	times            []int
	pages            []string
	sounds           []int
	reports          []Report
	next             func(int) (int, string)
}

func simulate(t *testing.T) *simulation {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	cfg := filepath.Join(root, ".config", directory)
	if err := os.MkdirAll(cfg, 0700); err != nil {
		t.Fatal(err)
	}
	data := read(t, "testdata/replay/replay.toml")
	if err := os.WriteFile(filepath.Join(cfg, "config.toml"), bytes.ReplaceAll(data, []byte("userscript"), []byte("none")), 0600); err != nil {
		t.Fatal(err)
	}
	s := &simulation{start: time.Date(2026, 12, 21, 0, 0, 0, 0, time.FixedZone("west", -5*3600)), dir: filepath.Join(root, ".local/state", directory)}
	s.now = s.start
	s.Runner = New(&s.out, &s.diagnostics, func(r Report) { s.reports = append(s.reports, r) })
	s.Now = func() time.Time { return s.now }
	waits := 0
	s.Wait = func(ctx context.Context, d time.Duration) error {
		waits++
		if d <= 0 || waits > 80 {
			t.Fatalf("invalid wait %v at %v", d, s.times)
		}
		s.now = s.now.Add(d)
		return ctx.Err()
	}
	s.Listen = func(network, addr string) (net.Listener, error) {
		t.Fatalf("unexpected bind %s", addr)
		return nil, nil
	}
	s.Open = func(ctx context.Context, page string) error { s.pages = append(s.pages, page); return nil }
	s.Play = func(ctx context.Context, kind string, n int) error { s.sounds = append(s.sounds, n); return nil }
	s.Client.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != feedURL || req.Method != "GET" || req.Header.Get("Cache-Control") != "no-cache" || req.Header.Get("User-Agent") != directory || req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" {
			t.Fatal(req)
		}
		if d, ok := req.Context().Deadline(); !ok || time.Until(d) > 10*time.Second || time.Until(d) < 9*time.Second {
			t.Fatalf("request deadline %v", d)
		}
		i := len(s.times)
		s.times = append(s.times, int(s.now.Sub(s.start)/time.Second))
		stamp, body := s.next(i)
		if body == "" {
			return nil, errors.New("offline")
		}
		h := http.Header{}
		h.Set("Last-Modified", s.start.Add(time.Duration(stamp)*time.Second).UTC().Format(http.TimeFormat))
		return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	return s
}

func (s *simulation) run(t *testing.T, n int, opts Options) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	wait := s.Wait
	s.Wait = func(ctx context.Context, d time.Duration) error {
		if len(s.times) == n {
			cancel()
			return context.Canceled
		}
		if len(s.times) > n {
			t.Fatal("extra request")
		}
		return wait(ctx, d)
	}
	defer func() { s.Wait = wait }()
	if err := s.Run(ctx, opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation: %v", err)
	}
}

func syntheticRow(id int, cpu string, ram, price int, ipv4 float64) string {
	return fmt.Sprintf(`{"Id":%d,"Hardware":{"CPU":{"Name":%q},"RAM":{"Size":%d},"Storage":{"Disks":["HDD"],"Details":{}}},
"Prices":{"monthly":{"EUR":%d}},"IPPrices":{"monthly":{"EUR":%g}},
"Details":{"Datacenter":{"Name":"FSN1"},"Description":["RAM DDR4"]}}`, id, cpu, ram, price, ipv4)
}

func single(price int) string {
	return `{"server":[` + syntheticRow(3132443, "Intel Core i7-6700", 32, price, 0) + `]}`
}

const emptyFeed = `{"server":[]}`

func TestAlertMinimum(t *testing.T) {
	s := simulate(t)
	prices := []int{130, 130, 135, 0, 132, 129, 129}
	s.next = func(i int) (int, string) {
		if prices[i] == 0 {
			return 60 * i, emptyFeed
		}
		return 60 * i, strings.Replace(single(prices[i]), `"Size":32`, `"Size":64`, 1)
	}
	s.start = time.Date(2026, 12, 20, 21, 29, 8, 0, time.FixedZone("west", -5*3600))
	s.now = s.start
	s.run(t, 6, Options{})
	if !slices.Equal(s.sounds, []int{5, 5}) || len(s.reports[0].Hits) != 1 || len(s.reports[5].Hits) != 1 {
		t.Fatalf("hits %v %v", s.sounds, s.reports)
	}
	s.run(t, 7, Options{})
	data := read(t, filepath.Join(s.dir, "sightings.jsonl"))
	if len(s.pages) != 3 || bytes.Count(data, []byte("\n")) != 4 || !bytes.Contains(data, []byte("2026-12-20T21:29:08")) {
		t.Fatalf("%v %s", s.pages, data)
	}
}

func TestCadence(t *testing.T) {
	s := simulate(t)
	s.next = func(i int) (int, string) {
		switch i {
		case 0:
			return 0, emptyFeed
		case 1:
			return 29, single(85)
		case 2:
			return 30, emptyFeed
		}
		if s.now.Sub(s.start) >= 123*time.Second {
			return 59, emptyFeed
		}
		return -5, single(85)
	}
	s.run(t, 31, Options{})
	want := []int{0, 3, 4}
	for i := 63; i <= 80; i++ {
		want = append(want, i)
	}
	want = append(want, 85, 90, 95, 100, 105, 110, 115, 120, 123, 124)
	if !slices.Equal(want, s.times) || len(s.pages) != 1 || len(s.reports) != 3 || !strings.Contains(string(read(t, filepath.Join(s.dir, "watch.log"))), "NO NEW FEED") {
		t.Fatalf("times %v, reports %v", s.times, s.reports)
	}
}

func TestFailureStreak(t *testing.T) {
	s := simulate(t)
	s.next = func(i int) (int, string) {
		if i == 0 {
			return 0, emptyFeed
		}
		if i == 1 {
			return 1, single(85)
		}
		if i == 11 && strings.Contains(s.out.String(), "10 times") {
			t.Fatal("early failure warning")
		}
		if i == 12 && !strings.Contains(s.out.String(), "10 times") {
			t.Fatal("missing failure warning")
		}
		if i == 13 {
			return 720, single(85)
		}
		return 0, ""
	}
	s.run(t, 15, Options{})
	if len(s.reports) != 2 || len(s.pages) != 1 || len(s.reports[1].Hits) != 1 || strings.Count(s.out.String(), "10 times") != 1 || strings.Count(s.out.String(), "reachable again") != 1 || strings.Count(s.diagnostics.String(), "offline") != 12 {
		t.Fatalf("%v %s %s", s.reports, s.out.String(), s.diagnostics.String())
	}
}

func TestHistoryFaults(t *testing.T) {
	for _, name := range []string{"sightings.jsonl", "watch.log", "partial", "write"} {
		t.Run(name, func(t *testing.T) {
			s := simulate(t)
			if err := os.MkdirAll(s.dir, 0700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(s.dir, "sightings.jsonl")
			if name == "partial" {
				if err := os.WriteFile(path, []byte(`{"id":1,"price":2}`), 0600); err != nil {
					t.Fatal(err)
				}
			} else if name != "write" {
				if err := os.Mkdir(filepath.Join(s.dir, name), 0700); err != nil {
					t.Fatal(err)
				}
			}
			s.next = func(i int) (int, string) {
				if name == "write" && i == 0 {
					if err := os.Mkdir(path, 0700); err != nil {
						t.Fatal(err)
					}
				}
				return 60 * i, single(85)
			}
			s.run(t, 2, Options{})
			if len(s.pages) != 1 || s.diagnostics.Len() == 0 {
				t.Fatalf("%v %s", s.pages, s.diagnostics.String())
			}
			if name == "partial" && string(read(t, path)) != `{"id":1,"price":2}` {
				t.Error("changed unterminated history")
			}
		})
	}
}

func TestURL(t *testing.T) {
	if got := page("AMD X/ + & = # ? % é", 0); got != "https://www.hetzner.com/sb/?freetext=X/%20%2B%20%26%20%3D%20%23%20%3F%20%25%20%C3%A9" {
		t.Fatal(got)
	}
}

func TestNoRedirect(t *testing.T) {
	s := simulate(t)
	calls := 0
	s.Client.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://example.invalid/"}}, Body: http.NoBody}, nil
	})
	err := s.Run(t.Context(), Options{List: true})
	if err == nil || !strings.Contains(err.Error(), "302") || calls != 1 {
		t.Fatal(err, calls)
	}
}

func TestCancelRetry(t *testing.T) {
	s := simulate(t)
	s.next = func(i int) (int, string) {
		if i == 0 {
			return 0, emptyFeed
		}
		return 1, single(85)
	}
	s.run(t, 2, Options{})
	if len(s.reports) != 1 || len(s.pages) != 0 || s.diagnostics.Len() != 0 || len(read(t, filepath.Join(s.dir, "sightings.jsonl"))) != 0 {
		t.Fatal(s.reports, s.pages, s.diagnostics.String())
	}
}

func TestUnknownRestart(t *testing.T) {
	s := simulate(t)
	cfg := string(read(t, "testdata/replay/replay.toml"))
	path := filepath.Join(t.TempDir(), "any.toml")
	cfg = strings.Replace(cfg, `cpus = ["core", "xeon"]`, "", 1)
	if err := os.WriteFile(path, []byte(strings.Replace(cfg, "userscript", "none", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	s.next = func(i int) (int, string) {
		return i * 60, strings.Replace(single(85), "Intel Core i7-6700", "Intel Xeon Mystery", 1)
	}
	s.run(t, 2, Options{Config: path})
	s.run(t, 3, Options{Config: path})
	if len(s.pages) != 0 || len(s.reports) != 3 || len(s.reports[0].Unknown) != 1 || len(s.reports[1].Unknown) != 0 || len(s.reports[2].Unknown) != 1 {
		t.Fatal(s.reports)
	}
}

func TestNoOrderInjection(t *testing.T) {
	s := simulate(t)
	s.next = func(i int) (int, string) {
		return i * 60, strings.Replace(single(85), "Intel Core i7-6700", "Intel Core &p=3#auction-watch-order=8", 1)
	}
	s.run(t, 1, Options{})
	if !slices.Equal(s.pages, []string{"https://www.hetzner.com/sb/?freetext=Core%20%26p%3D3%23auction-watch-order%3D8"}) {
		t.Fatal(s.pages)
	}
	if got := page("AMD Intel X", 1); got != "https://www.hetzner.com/sb/?freetext=Intel%20X#auction-watch-order=1" {
		t.Fatal(got)
	}
}

func TestLegacyStateAndDDR(t *testing.T) {
	s := simulate(t)
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(s.dir, "sightings.jsonl")
	old := "{\"id\":3132443,\"price\":85}\n"
	if err := os.WriteFile(p, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	s.next = func(i int) (int, string) {
		row := single(85 - i)
		row = strings.ReplaceAll(row, "DDR4", "")
		if i == 1 {
			row = strings.ReplaceAll(single(84), "DDR4", "DDR5")
		}
		return i * 60, row
	}
	s.run(t, 2, Options{})
	b := string(read(t, p))
	if !strings.HasPrefix(b, old) || strings.Count(b, "\n") != 2 || !strings.Contains(b, `"ddr":5`) || s.reports[0].Hits[0].DDR != 4 || len(s.pages) != 2 {
		t.Fatal(b, s.reports)
	}
}

func TestSynchronousCancellation(t *testing.T) {
	s := simulate(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.next = func(i int) (int, string) { return 0, string(read(t, "testdata/replay/53.json")) }
	s.Open = func(ctx context.Context, target string) error {
		s.pages = append(s.pages, target)
		cancel()
		return ctx.Err()
	}
	err := s.Run(ctx, Options{})
	if !errors.Is(err, context.Canceled) || len(s.pages) != 1 || len(s.sounds) != 0 || len(s.times) != 1 {
		t.Fatal(err, s.pages, s.sounds)
	}
}

func TestSampleWatch(t *testing.T) {
	s := simulate(t)
	s.next = func(int) (int, string) {
		var rows []string
		for i := 1; i <= 11; i++ {
			rows = append(rows, syntheticRow(i, "AMD EPYC 7502P", 256, 180, 1.7))
		}
		return 0, `{"server":[` + strings.Join(rows, ",") + "]}"
	}
	err := s.Run(t.Context(), Options{Once: true, Config: "../../../../autark8s-tools/share/hetzner-auction-watch.example.toml"})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.pages) != 11 || !slices.Equal(s.sounds, []int{5}) || len(s.reports[0].Hits) != 11 {
		t.Fatal(s.pages, s.sounds)
	}
	for i, v := range s.reports[0].Hits {
		if v.Price != 181.70 || fmt.Sprintf("%.0f %.0f", v.Big*100, v.Fast*100) != "151 23" || s.pages[i] != fmt.Sprintf("https://www.hetzner.com/sb/?freetext=EPYC%%207502P#auction-watch-order=%d", i+1) {
			t.Fatal(v, s.pages)
		}
	}
}

func TestPollCrossesDeadline(t *testing.T) {
	s := simulate(t)
	s.next = func(i int) (int, string) {
		switch i {
		case 0:
			return 0, emptyFeed
		case 1:
			return 1, single(84)
		default:
			s.now = s.start.Add(61 * time.Second)
			return 2, single(85)
		}
	}
	s.run(t, 3, Options{})
	if len(s.reports) != 2 || len(s.reports[1].Hits) != 1 || s.reports[1].Hits[0].Price != 85 {
		t.Fatal(s.reports)
	}
}

func TestUnsafeMessage(t *testing.T) {
	s := simulate(t)
	s.Client.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		return nil, errors.New("bad\x1b[2J\a\nHIT\u202e")
	})
	s.Wait = func(context.Context, time.Duration) error { return context.Canceled }
	s.run(t, 1, Options{})
	for _, text := range []string{s.diagnostics.String(), string(read(t, filepath.Join(s.dir, "watch.log")))} {
		if strings.Count(text, "\n") != 1 || strings.ContainsAny(text, "\x1b\a\u202e") || !strings.Contains(text, "bad") {
			t.Fatalf("%q", text)
		}
	}
}

func TestDiagnosticIgnoresInvalidConfig(t *testing.T) {
	s := simulate(t)
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), ".config", directory, "config.toml"), []byte("[unclosed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.OpenOrder(t.Context(), 9); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.pages, []string{"https://www.hetzner.com/sb/?freetext=#auction-watch-order=9"}) || len(s.sounds) != 0 {
		t.Fatal(s.pages)
	}
}
