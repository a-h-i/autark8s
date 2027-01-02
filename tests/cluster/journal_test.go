// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func proxy() APIProxy {
	return APIProxy{"small", "small-host-2", map[string]string{
		"small-cp-1": "small-host", "small-cp-2": "small-host-2", "small-cp-3": "small-host-3",
	}}
}

// The two HAProxy 3.0.5 excerpts retain the bounding requests and both copies of each transition.
func journal(t *testing.T, name string) (string, string, string) {
	t.Helper()
	raw := recording(t, "testdata/haproxy-"+name+".jsonl")
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	cursor := func(line string) string {
		var row map[string]string
		if err := json.Unmarshal([]byte(line), &row); err != nil || row["__CURSOR"] == "" {
			t.Fatal("missing recorded cursor")
		}
		return row["__CURSOR"]
	}
	return raw, cursor(lines[0]), cursor(lines[len(lines)-1])
}

func TestRecordedAPIOutages(t *testing.T) {
	raw, first, last := journal(t, "normal")
	pair, start, end := journal(t, "pair")
	without := func(server string) string {
		var keep []string
		for line := range strings.Lines(raw) {
			if !strings.Contains(line, "Server kubernetes_small/"+server+" ") {
				keep = append(keep, line)
			}
		}
		return strings.Join(keep, "")
	}
	replace := func(old, new string) string { return strings.ReplaceAll(raw, old, new) }
	for _, tc := range []struct{ name, raw, first, last, want string }{
		{"normal", raw, first, last, ""},
		{"double reboot", pair, start, end, "overlap"},
		{"local absent despite tracked and Talos lines", without("small-cp-2"), first, last, "small-cp-2 never went DOWN"},
		{"remote absent", without("small-host"), first, last, "small-cp-1 never went DOWN"},
		{"equal", replace("2162219351", "2115426947"), first, last, "gap 8s"},
		{"too short", replace("2162219351", "2114426947"), first, last, "gap 7s"},
		{"just enough", replace("2162219351", "2115426948"), first, last, ""},
		{"second worker", strings.Replace(raw, `"_PID":"15495"`, `"_PID":"15496"`, 1), first, last, "worker changed"},
		{"restart", strings.Replace(raw, "e8735b6f", "e8735b60", 1), first, last, "worker changed"},
		{"reload", replace("Layer6 timeout", "Reloading HAProxy"), first, last, "reload"},
		{"suppression", replace("Layer6 timeout", "Suppressed 3 messages"), first, last, "suppressed"},
		{"no bounding traffic", replace("] kubernetes kubernetes_small_here/", "] other other/"), first, last, "bounding request"},
		{"no start", raw, "absent", last, "start cursor"},
		{"no end", raw, first, "absent", "end cursor"},
		{"clock went back", replace("2162219351", "2107426946"), first, last, "backwards"},
		{"bad JSON", "{", first, last, "journal entry"},
		{"unknown state", replace("small-host-3 is UP", "small-host-3 is UNKNOWN"), first, last, "unrecognized"},
		{"without recovery", replace("kubernetes_small/small-host-3 is UP", "talos_small/small-host-3 is UP"), first, last, "small-cp-3 still DOWN"},
		{"extra", replace("small-host-3 is", "unexpected is"), first, last, "unknown server"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := proxy().CheckJournal(tc.raw, tc.first, tc.last, 8*time.Second)
			wantReason(t, err, tc.want)
		})
	}
}

func wantReason(t *testing.T, err error, want string) {
	t.Helper()
	if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
		t.Errorf("got %v, want %q", err, want)
	}
}

func TestRepeatedAPIBlink(t *testing.T) {
	raw, first, last := journal(t, "normal")
	_, rest, _ := strings.Cut(raw, "\n")
	blink := strings.Join(strings.Split(rest, "\n")[:4], "\n") + "\n"
	blink = strings.NewReplacer("2031310074", "2410000000", "2107426947", "2420000000").Replace(blink)
	i := strings.LastIndex(strings.TrimSpace(raw), "\n") + 1
	wantReason(t, proxy().CheckJournal(raw[:i]+blink+raw[i:], first, last, 8*time.Second), "")
	early := strings.ReplaceAll(blink, "2410000000", "2389338014")
	wantReason(t, proxy().CheckJournal(raw[:i]+early+raw[i:], first, last, 8*time.Second), "gap 5s")
	same := strings.ReplaceAll(early, "small-host is", "small-host-3 is")
	wantReason(t, proxy().CheckJournal(raw[:i]+same+raw[i:], first, last, 8*time.Second), "")
}

func TestProxyMustDistinguishEveryControlPlane(t *testing.T) {
	p := proxy()
	p.Hosts["small-cp-3"] = "small-host"
	_, err := p.servers()
	wantReason(t, err, "share")
	_, err = APIProxy{Cluster: "small", Host: "other", Hosts: proxy().Hosts}.servers()
	wantReason(t, err, "observer")
}

func TestDetectionMargin(t *testing.T) {
	const defaults = "defaults\n  timeout connect 5s\n  default-server inter 2s fall 2 rise 1\n"
	for _, tc := range []struct {
		config string
		want   time.Duration
	}{
		{defaults, 8 * time.Second},
		{strings.Replace(defaults, "2s", "1500ms", 1), 6 * time.Second},
		{"defaults", 0},
		{defaults + "  timeout check 1s", 0},
		{defaults + "  server other 192.0.2.3 check inter 3s", 0},
		{defaults + "  spread-checks 10", 0},
		{defaults + defaults, 0},
	} {
		got, err := DetectionMargin(tc.config)
		if got != tc.want || (err != nil) != (tc.want == 0) {
			t.Errorf("%q: got %v, %v, want %v", tc.config, got, err, tc.want)
		}
	}
}

func TestOnlyKubernetesTrafficBoundsTheJournal(t *testing.T) {
	raw, _, last := journal(t, "normal")
	got, err := proxy().RequestCursor(raw)
	if err != nil || got != last {
		t.Fatal(got, err)
	}
	_, err = proxy().RequestCursor(strings.ReplaceAll(raw, "] kubernetes ", "] talos "))
	wantReason(t, err, "no Kubernetes request")
}
