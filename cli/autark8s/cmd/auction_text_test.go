// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAuctionDisplayBoundary(t *testing.T) {
	a := newAuction(t, auctionConfig)
	cpu := "Intel Core é#&\x1b[2J\nHIT\u202e"
	dc := "FSN1\r\u0085\u2066"
	quoted := func(s string) string {
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	known := strings.Replace(auctionRow(1, auctionCore, 32, "FSN1", 85), `"FSN1"`, quoted(dc), 1)
	unknown := strings.ReplaceAll(auctionRow(2, "unknown", 32, "FSN1", 85), `"unknown"`, quoted(cpu))
	unknown = strings.Replace(unknown, `"500 GB SSD"`, quoted("512\u00a0GB SSD\a\u2028"), 1)
	unrelated := auctionRow(3, auctionCore, 32, "NBG1", 85)
	a.body = auctionFeed(known, unknown, unrelated, auctionRow(4, auctionCore, 32, "FSN2", 85))
	check := func(s string, lines int) {
		t.Helper()
		if strings.ContainsAny(s, "\x1b\a\r\u0085\u2066\u202e\u2028") || strings.Count(strings.TrimSpace(s), "\n") != lines-1 {
			t.Fatalf("unsafe or unexpected output %q", s)
		}
	}
	list := a.execute("", 1, "list")
	check(list, 3)
	auctionContains(t, list, "NEW CPU", "Core é", `\u202e`, `\u2066`, "#4")
	a.effects(0)
	once := a.execute("", 1, "watch", "--once")
	check(once, 7)
	auctionContains(t, once, "512\u00a0GB SSD", `\u2028`, `\u202e`, `\u2066`, "HIT #4")
	a.effects(5, auctionPage+"Core%20i7-6700#auction-watch-order=1", auctionPage+"Core%20i7-6700#auction-watch-order=4", auctionPage+"Core%20%C3%A9%23%26%1B%5B2J%0AHIT%E2%80%AE#auction-watch-order=2")
	check(auctionRead(t, a.state+"watch.log"), 2)
	rows := strings.Split(strings.TrimSpace(auctionRead(t, a.state+"sightings.jsonl")), "\n")
	if len(rows) != 4 {
		t.Fatal(len(rows))
	}
	for i, line := range rows {
		var record struct{ CPU, DC string }
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatal(err)
		}
		if i == 0 && record.DC != dc || i == 1 && record.CPU != cpu {
			t.Fatalf("altered sighting %q", line)
		}
	}
}

func TestAuctionConfigGuide(t *testing.T) {
	a := newAuction(t, "")
	out := a.execute(a.config, 0, "list")
	auctionContains(t, out, "hetzner-auction-watch.example.toml", "https://autark8s.org/docs/latest/cli/autark8s-hetzner-auction-watch/")
	a.effects(0)
}
