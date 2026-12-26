// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const auctionConfig = `
[listings]
datacenters = ["FSN"]
min_ram_gb = 32
[alert]
cpus = ["core", "xeon"]
min_ram_gb = 32
max_price = 140
threshold = 0.15
order = "userscript"
[baseline.big_memory]
cpu_mark = 10000
ram_gb = 32
price = 86.7
[baseline.fast_cores]
single_thread = 2000
price = 86.7
ddr5_bonus = 1.25
[passmark]
"Intel Core i7-6700" = [10000, 2000]
"Intel Core i5-12500" = [15000, 3000]
`

const playerStub = `#!/bin/sh
printf '%s\n' "$*" >> "$HOME/sounds"
`

const auctionPage = "https://www.hetzner.com/sb/?freetext="

type auctionFixture struct {
	t                          *testing.T
	config, state, body, stamp string
	polls, bells               int
	openerPath                 string
}

func (a *auctionFixture) RoundTrip(r *http.Request) (*http.Response, error) {
	a.polls++
	if r.Method != "GET" || r.URL.String() != "https://www.hetzner.com/_resources/app/data/app/live_data_sb.json" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
		a.t.Error("expected anonymous auction feed GET")
		return nil, fmt.Errorf("unexpected request")
	}
	if a.body == "" {
		return nil, fmt.Errorf("fixture offline")
	}
	h := http.Header{"Content-Type": {"application/json"}}
	if a.stamp != "" {
		h.Set("Last-Modified", a.stamp)
	}
	return &http.Response{StatusCode: 200, Status: "200 OK", Header: h, Body: io.NopCloser(strings.NewReader(a.body)), Request: r}, nil
}

func newAuction(t *testing.T, config string) *auctionFixture {
	t.Helper()
	home := t.TempDir()
	t.Chdir(home)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home+"/config")
	t.Setenv("XDG_STATE_HOME", home+"/state")
	t.Setenv("XDG_CACHE_HOME", home+"/cache")
	t.Setenv("PATH", t.TempDir())
	for _, tool := range []string{"open", "xdg-open"} {
		stubTool(t, tool, `#!/bin/sh
printf '%s\n' "$@" >> "$HOME/pages"
`)
	}
	openerPath := os.Getenv("PATH")
	for _, tool := range []string{"afplay", "pw-play", "paplay"} {
		stubTool(t, tool, playerStub)
	}
	a := &auctionFixture{t: t, openerPath: openerPath, config: home + "/config/hetzner-auction-watch/config.toml", state: home + "/state/hetzner-auction-watch/", stamp: "Mon, 21 Dec 2026 02:29:02 GMT"}
	if config != "" {
		writeFile(t, a.config, config)
	}
	old := http.DefaultTransport
	http.DefaultTransport = a
	t.Cleanup(func() { http.DefaultTransport = old })
	return a
}

func captureAuction(t *testing.T, args ...string) (string, error) {
	t.Helper()
	direct, err := os.Create("direct-output")
	if err != nil {
		t.Fatal(err)
	}
	stdout, stderr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = direct, direct
	defer func() { os.Stdout, os.Stderr = stdout, stderr; direct.Close() }()
	out, err := run(t, append([]string{"hetzner", "auction"}, args...)...)
	return out + auctionRead(t, "direct-output"), err
}

func (a *auctionFixture) execute(failure string, polls int, args ...string) string {
	t := a.t
	t.Helper()
	a.polls = 0
	writeFile(t, "pages", "")
	writeFile(t, "sounds", "")
	out, err := captureAuction(t, args...)
	a.bells = strings.Count(out, "\a")
	out = strings.ReplaceAll(out, "\a", "<BEL>")
	if err != nil {
		out += "\n" + strings.ReplaceAll(err.Error(), "\a", "<BEL>")
	}
	if strings.Contains(out, "unknown flag:") || (err == nil) != (failure == "") || !strings.Contains(strings.ToLower(out), strings.ToLower(failure)) {
		t.Fatalf("%v expected failure %q, got %s", args, failure, out)
	}
	if a.polls != polls {
		t.Errorf("got %d polls, want %d", a.polls, polls)
	}
	return out
}

func auctionRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (a *auctionFixture) effects(sounds int, pages ...string) {
	t := a.t
	t.Helper()
	if got := strings.Split(strings.TrimSuffix(auctionRead(t, "pages"), "\n"), "\n"); strings.Join(got, "\n") != strings.Join(pages, "\n") {
		t.Errorf("opened %q, want %q", got, pages)
	}
	var plays string
	bells := 0
	if sounds != 0 {
		mac, linux := "Glass.aiff", "complete.oga"
		if sounds == 2 {
			mac, linux = "Sosumi.aiff", "dialog-warning.oga"
		}
		file := "/System/Library/Sounds/" + mac
		if runtime.GOOS == "linux" {
			file = "/usr/share/sounds/freedesktop/stereo/" + linux
			_, err := os.Stat(file)
			if os.IsNotExist(err) || os.Getenv("PATH") == a.openerPath {
				bells = sounds
			} else if err != nil {
				t.Fatal(err)
			}
		}
		plays = strings.Repeat(file+"\n", sounds-bells)
	}
	if got := auctionRead(t, "sounds"); got != plays || a.bells != bells {
		t.Errorf("got player calls %q and %d bells, want %q and %d bells", got, a.bells, plays, bells)
	}
}

func (a *auctionFixture) noState() {
	a.t.Helper()
	entries, err := os.ReadDir(a.state)
	if len(entries) > 0 || (err != nil && !os.IsNotExist(err)) {
		a.t.Errorf("unexpected auction state %v (%v)", entries, err)
	}
}

func auctionContains(t *testing.T, out string, terms ...string) {
	t.Helper()
	for _, term := range terms {
		if !strings.Contains(strings.ToLower(out), strings.ToLower(term)) {
			t.Errorf("missing %q in %q", term, out)
		}
	}
}

func TestAuctionExplicitOrder(t *testing.T) {
	for name, cfg := range map[string]string{"missing": "", "none": strings.Replace(auctionConfig, "userscript", "none", 1)} {
		t.Run(name, func(t *testing.T) {
			a := newAuction(t, cfg)
			out := a.execute("", 0, "watch", "--open-order", "3114532")
			auctionContains(t, out, "confirm", "Robot")
			a.effects(0, auctionPage+"#auction-watch-order=3114532")
			a.noState()
		})
	}
}

func TestAuctionRefusesInvalidDiagnostic(t *testing.T) {
	for _, args := range [][]string{{"0"}, {"-1"}, {"abc"}, {"3114532", "--once"}, {"3114532", "--threshold", "0.05"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			a := newAuction(t, auctionConfig)
			a.execute("open-order", 0, append([]string{"watch", "--open-order"}, args...)...)
			a.effects(0)
			a.noState()
		})
	}
}

func auctionRow(id int, cpu string, ram int, dc string, eur float64) string {
	return fmt.Sprintf(`{"Id":%d,"Hardware":{"CPU":{"Name":%q},"RAM":{"Size":%d,"ecc":false},"Storage":{"Disks":["500 GB SSD"],"Details":{"sata":[500]}}},"Prices":{"monthly":{"EUR":%g},"setup":{"EUR":99}},"IPPrices":{"monthly":{"EUR":1.7}},"Details":{"Datacenter":{"Name":%q},"Description":[%q,"RAM DDR4"],"Specials":[]}}`, id, cpu, ram, eur, dc, cpu)
}

func auctionFeed(rows ...string) string { return `{"server":[` + strings.Join(rows, ",") + `]}` }

const auctionCore = "Intel Core i7-6700"

func TestAuctionNoneSearchesWithoutOrderingOrReminding(t *testing.T) {
	a := newAuction(t, strings.Replace(auctionConfig, "userscript", "none", 1))
	writeFile(t, a.state+"robot-sign-in", "signed-out\n")
	a.body = auctionFeed(auctionRow(3132443, auctionCore, 32, "FSN1-DC8", 85))
	out := a.execute("", 1, "watch", "--once")
	auctionContains(t, out, "HIT", "3132443")
	a.effects(5, auctionPage+"Core%20i7-6700")
}

func auctionRanking(t *testing.T, out string, ids ...string) {
	t.Helper()
	var got []string
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "%") && !strings.Contains(strings.ToUpper(line), "HIT") {
			got = append(got, regexp.MustCompile(`\b[0-9]{7}\b`).FindAllString(line, -1)...)
		}
	}
	if !slices.Equal(got, ids) {
		t.Errorf("ranking %v want %v\n%s", got, ids, out)
	}
}

func TestAuctionListSample(t *testing.T) {
	sample := auctionRead(t, filepath.Join("../../internal/hetzner/auction", "hetzner-auction-watch.example.toml"))
	a := newAuction(t, sample)
	a.body = auctionFeed(auctionRow(3132443, "AMD EPYC 7502", 128, "FSN1-DC8", 135.3), auctionRow(3136349, "AMD EPYC 7502", 256, "NBG1-DC3", 135.3), auctionRow(3133473, "AMD EPYC 7502", 256, "HEL1-DC1", 85), auctionRow(3132539, "AMD EPYC 7502", 32, "FSN1-DC8", 85), auctionRow(3137672, "AMD EPYC Mystery", 128, "FSN1-DC8", 85))
	out := a.execute("", 1, "list")
	auctionRanking(t, out, "3136349", "3132443")
	auctionContains(t, out, "AMD EPYC 7502", "128", "256", "DDR4", "FSN1-DC8", "NBG1-DC3", "137", "100%", "200%", "NEW CPU", "EPYC Mystery")
	a.effects(0)
	a.noState()
}

func TestAuctionOnceRanksAndRecordsOnRestart(t *testing.T) {
	a := newAuction(t, auctionConfig)
	a.body = auctionFeed(auctionRow(3133473, auctionCore, 32, "FSN1-DC8", 85), auctionRow(3132443, auctionCore, 32, "FSN1-DC8", 85), auctionRow(3136349, "Intel Core i5-12500", 64, "FSN1-DC3", 131), auctionRow(3137672, "Intel Xeon E3-1271V3", 32, "FSN1-DC14", 138), auctionRow(3132539, auctionCore, 32, "HEL1-DC1", 85))
	for range 2 {
		out := a.execute("", 1, "watch", "--once")
		auctionRanking(t, out, "3136349", "3133473", "3132443")
		auctionContains(t, out, "3 scored", "196%", "78%", "100%", "80%", "132.7", "86.7", "139.7", "Intel Xeon E3-1271V3")
		if strings.Count(out, "NEW CPU") != 1 || strings.Count(out, "HIT") != 4 {
			t.Errorf("expected one warning and four hits: %s", out)
		}
		a.effects(5, auctionPage+"Core%20i5-12500#auction-watch-order=3136349", auctionPage+"Core%20i7-6700#auction-watch-order=3133473", auctionPage+"Core%20i7-6700#auction-watch-order=3132443", auctionPage+"Xeon%20E3-1271V3#auction-watch-order=3137672")
	}
	type sighting struct {
		ID    int
		Price float64
	}
	var got []sighting
	for _, line := range strings.Split(strings.TrimSpace(auctionRead(t, a.state+"sightings.jsonl")), "\n") {
		var s sighting
		if err := json.Unmarshal([]byte(line), &s); err != nil {
			t.Fatal(err)
		}
		got = append(got, s)
	}
	want := []sighting{{3133473, 86.7}, {3132443, 86.7}, {3136349, 132.7}, {3137672, 139.7}, {3132539, 86.7}}
	if !slices.Equal(got, want) {
		t.Errorf("history %v want %v", got, want)
	}
}

func TestAuctionThresholdOverride(t *testing.T) {
	a := newAuction(t, "")
	cfg := strings.Replace(auctionConfig, "10000, 2000", "9000, 2000", 1)
	writeFile(t, "custom.toml", cfg)
	a.body = auctionFeed(auctionRow(3132443, auctionCore, 32, "FSN1-DC8", 85))
	out := a.execute("", 1, "watch", "--once", "--config", "custom.toml", "--threshold", "0.05")
	auctionContains(t, out, "90%")
	if strings.Contains(out, "HIT") {
		t.Error(out)
	}
	a.effects(0)
	out = a.execute("", 1, "watch", "--once", "--config", "custom.toml")
	auctionContains(t, out, "HIT", "90%")
	a.effects(5, auctionPage+"Core%20i7-6700#auction-watch-order=3132443")
	if auctionRead(t, "custom.toml") != cfg {
		t.Error("override changed config")
	}
}

func TestAuctionConfigErrors(t *testing.T) {
	for _, args := range [][]string{{"list"}, {"watch", "--once"}} {
		t.Run(args[0], func(t *testing.T) {
			a := newAuction(t, "")
			out := a.execute(a.config, 0, args...)
			auctionContains(t, out, "example")
			a.effects(0)
			for key, cfg := range map[string]string{
				"max_price": strings.Replace(auctionConfig, "max_price = 140", "", 1),
				"order":     strings.Replace(auctionConfig, "userscript", "automatic", 1),
				"cpus":      strings.Replace(auctionConfig, `["core", "xeon"]`, `"core"`, 1),
			} {
				writeFile(t, a.config, cfg)
				a.execute(key, 0, args...)
				a.effects(0)
			}
		})
	}
}

func TestAuctionRejectsIncompleteFeeds(t *testing.T) {
	valid := auctionRow(3132443, auctionCore, 32, "FSN1-DC8", 85)
	for _, args := range [][]string{{"list"}, {"watch", "--once"}} {
		for _, tc := range []struct{ name, body, stamp, cause string }{
			{"offline", "", "", "fixture offline"},
			{"missing stamp", auctionFeed(valid), "", "Last-Modified"},
			{"bad stamp", auctionFeed(valid), "yesterday", "Last-Modified"},
			{"bad row", auctionFeed(valid, "{}"), "Mon, 21 Dec 2026 02:29:02 GMT", "id"},
		} {
			t.Run(args[0]+"/"+tc.name, func(t *testing.T) {
				a := newAuction(t, auctionConfig)
				a.body, a.stamp = tc.body, tc.stamp
				out := a.execute(tc.cause, 1, args...)
				if strings.Contains(out, "HIT") {
					t.Error(out)
				}
				a.effects(0)
			})
		}
	}
}

func TestAuctionDamagedHistoryDoesNotSuppressAlerts(t *testing.T) {
	a := newAuction(t, auctionConfig)
	path := a.state + "sightings.jsonl"
	writeFile(t, path, "broken\n")
	a.body = auctionFeed(auctionRow(3132443, auctionCore, 32, "FSN1-DC8", 85))
	out := a.execute("", 1, "watch", "--once")
	auctionContains(t, out, "HIT", "sighting")
	a.effects(5, auctionPage+"Core%20i7-6700#auction-watch-order=3132443")
	if auctionRead(t, path) != "broken\n" {
		t.Error("damaged history changed")
	}
}

func TestAuctionOnceLimitsRankingButListShowsAll(t *testing.T) {
	a := newAuction(t, strings.Replace(auctionConfig, "max_price = 140", "max_price = 50", 1))
	var rows, ids []string
	for id := 3132400; id < 3132411; id++ {
		rows = append(rows, auctionRow(id, auctionCore, 32, "FSN1-DC8", 85))
		ids = append(ids, fmt.Sprint(id))
	}
	a.body = auctionFeed(rows...)
	out := a.execute("", 1, "list")
	auctionRanking(t, out, ids...)
	a.effects(0)
	a.noState()
	out = a.execute("", 1, "watch", "--once")
	auctionRanking(t, out, ids[:10]...)
	auctionContains(t, out, "11 scored")
	a.effects(0)
}

func TestAuctionSavedSignIn(t *testing.T) {
	for _, status := range []string{"signed-in", "signed-out"} {
		t.Run(status, func(t *testing.T) {
			a := newAuction(t, auctionConfig)
			writeFile(t, a.state+"robot-sign-in", status+"\n")
			a.body = auctionFeed(auctionRow(3132443, auctionCore, 32, "HEL1-DC8", 85))
			a.execute("", 1, "watch", "--once")
			if status == "signed-in" {
				a.effects(0)
				return
			}
			a.effects(2, "https://robot.hetzner.com/server")
			auctionContains(t, auctionRead(t, a.state+"watch.log"), "Robot")
		})
	}
}

func TestAuctionWithoutLinuxPlayers(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux terminal bell fallback")
	}
	for _, tools := range [][]string{nil, {"aplay"}} {
		t.Run(fmt.Sprint(tools), func(t *testing.T) {
			a := newAuction(t, auctionConfig)
			t.Setenv("PATH", a.openerPath)
			for _, tool := range tools {
				stubTool(t, tool, playerStub)
			}
			a.openerPath = os.Getenv("PATH")
			a.body = auctionFeed(auctionRow(3132443, auctionCore, 32, "FSN1-DC8", 85))
			a.execute("", 1, "watch", "--once")
			a.effects(5, auctionPage+"Core%20i7-6700#auction-watch-order=3132443")
			writeFile(t, a.state+"robot-sign-in", "signed-out\n")
			a.body = auctionFeed(auctionRow(3132443, auctionCore, 32, "HEL1-DC8", 85))
			a.execute("", 1, "watch", "--once")
			a.effects(2, "https://robot.hetzner.com/server")
		})
	}
}
