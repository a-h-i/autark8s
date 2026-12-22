// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package auction

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSignIn(t *testing.T) {
	s := simulate(t)
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		t.Fatal(err)
	}
	w := watcher{Runner: s.Runner, dir: s.dir, started: s.start}
	p := filepath.Join(s.dir, "robot-sign-in")
	check := func(minute int, word string, age, count int) {
		t.Helper()
		s.now = s.start.Add(time.Duration(minute) * time.Minute)
		if word != "" {
			if err := os.WriteFile(p, []byte(word+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			at := s.now.Add(-time.Duration(age) * time.Minute)
			if err := os.Chtimes(p, at, at); err != nil {
				t.Fatal(err)
			}
		}
		w.remind(t.Context())
		if len(s.pages) != count || len(s.sounds) != count {
			t.Fatalf("minute %d got %v %v", minute, s.pages, s.sounds)
		}
	}
	check(0, "", 0, 0)
	check(0, "signed-out", 60, 0)
	check(14, "", 0, 0)
	check(15, "", 0, 1)
	check(44, "", 0, 1)
	check(45, "", 0, 2)
	check(46, "signed-in", 0, 2)
	check(60, "", 0, 2)
	check(61, "", 0, 3)
	check(62, "signed-in", 0, 3)
	check(63, "signed-out", 0, 4)
	for i, p := range s.pages {
		if p != "https://robot.hetzner.com/server" || s.sounds[i] != 2 {
			t.Fatal(s.pages, s.sounds)
		}
	}
}

func TestListener(t *testing.T) {
	s := simulate(t)
	var addr string
	s.Listen = func(network, target string) (net.Listener, error) {
		if target != "127.0.0.1:47615" {
			t.Fatal(target)
		}
		l, err := net.Listen(network, "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr = l.Addr().String()
		return l, nil
	}
	var partial net.Conn
	s.next = func(i int) (int, string) {
		path := filepath.Join(s.dir, "robot-sign-in")
		client := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}
		defer client.CloseIdleConnections()
		for _, tc := range []struct {
			word, want string
			status     int
		}{{"signed-out", "signed-out", 204}, {"signed-in", "signed-in", 204}, {"junk", "signed-in", 400}, {"signed-out" + strings.Repeat(" ", 40), "signed-in", 400}} {
			before, _ := os.Stat(path)
			res, err := client.Post("http://"+addr+"/", "text/plain", strings.NewReader(tc.word))
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != tc.status || string(read(t, path)) != tc.want+"\n" {
				t.Fatal(tc, res.Status)
			}
			after, _ := os.Stat(path)
			if tc.status == 400 && !os.SameFile(before, after) {
				t.Error("invalid POST replaced report")
			}
		}
		var err error
		partial, err = net.DialTimeout("tcp", addr, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprint(partial, "POST / HTTP/1.1\r\n")
		return 0, emptyFeed
	}
	s.run(t, 1, Options{Config: "testdata/replay/replay.toml"})
	defer partial.Close()
	l, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	s.Listen = func(string, string) (net.Listener, error) { return nil, errors.New("port busy") }
	s.next = func(int) (int, string) { return 0, single(85) }
	s.run(t, 2, Options{Config: "testdata/replay/replay.toml"})
	if len(s.pages) != 1 || !strings.Contains(s.diagnostics.String(), "port busy") {
		t.Fatalf("%v %s", s.pages, s.diagnostics.String())
	}
}

func TestWaitCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := wait(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestConcurrentReports(t *testing.T) {
	s := simulate(t)
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		t.Fatal(err)
	}
	w := watcher{Runner: s.Runner, dir: s.dir, started: s.start}
	if err := saveStatus(s.dir, "signed-in"); err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for _, word := range []string{"signed-in", "signed-out"} {
		group.Go(func() {
			for range 20 {
				r := httptest.NewRequest("POST", "/", strings.NewReader(word))
				response := httptest.NewRecorder()
				w.receive(response, r)
				if response.Code != 204 {
					t.Errorf("%s returned %d", word, response.Code)
				}
				if _, err := w.problem(s.now); err != nil {
					t.Error(err)
				}
			}
		})
	}
	group.Wait()
	bad := watcher{dir: filepath.Join(s.dir, "missing")}
	for _, tc := range []struct {
		method, path string
		want         int
	}{{"POST", "/", 500}, {"GET", "/", 405}, {"POST", "/other", 400}} {
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader("signed-out"))
		response := httptest.NewRecorder()
		bad.receive(response, r)
		if response.Code != tc.want {
			t.Error(tc, response.Code)
		}
	}
}

func TestStatusFaults(t *testing.T) {
	s := simulate(t)
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		t.Fatal(err)
	}
	w := watcher{Runner: s.Runner, dir: s.dir, started: s.start}
	p := filepath.Join(s.dir, "robot-sign-in")
	set := func(word string, minute int) {
		t.Helper()
		if err := os.WriteFile(p, []byte(word), 0600); err != nil {
			t.Fatal(err)
		}
		at := s.start.Add(time.Duration(minute) * time.Minute)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	check := func(minute, alerts, warnings, recoveries int) {
		t.Helper()
		s.now = s.start.Add(time.Duration(minute) * time.Minute)
		w.remind(t.Context())
		if len(s.pages) != alerts || strings.Count(s.diagnostics.String(), "\n") != warnings || strings.Count(s.out.String(), "signed in to Robot again") != recoveries {
			t.Fatalf("minute %d got %v %q %q", minute, s.pages, s.diagnostics.String(), s.out.String())
		}
	}
	set("", -60)
	check(0, 0, 1, 0)
	check(14, 0, 1, 0)
	check(15, 1, 1, 0)
	check(44, 1, 1, 0)
	check(45, 2, 1, 0)
	set("truncated", 46)
	check(46, 2, 1, 0)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p, 0700); err != nil {
		t.Fatal(err)
	}
	check(47, 2, 2, 0)
	check(48, 2, 2, 0)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	set("signed-in\n", 49)
	check(49, 2, 2, 1)
	set("bogus", 52)
	check(66, 2, 3, 1)
	check(67, 3, 3, 1)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	check(120, 3, 3, 1)
	if strings.Contains(s.out.String(), "SIGNED OUT") || strings.Count(s.out.String(), "no word from the userscript") != 3 {
		t.Fatalf("inferred status from invalid data: %q", s.out.String())
	}
}
