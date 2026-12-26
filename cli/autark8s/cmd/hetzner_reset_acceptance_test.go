// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
)

const resetBootRead = "GET /boot/101"

type resetFixture struct {
	*rescueRobot
	boot    map[string]any
	faultAt string
	status  int
	body    string
}

func resetMode(active bool) map[string]any {
	return map[string]any{"server_number": 101, "server_ip": rescueIP, "active": active, "password": "fixture-rescue-password", "extra": "raw-sentinel\x1b[31m"}
}

func newResetFixture(t *testing.T) *resetFixture {
	t.Helper()
	f := &resetFixture{rescueRobot: rescueProject(t), boot: map[string]any{"rescue": resetMode(false), "linux": resetMode(false), "vnc": resetMode(false), "windows": nil}}
	http.DefaultTransport = f
	return f
}

func (f *resetFixture) RoundTrip(r *http.Request) (*http.Response, error) {
	op := r.Method + " " + r.URL.Path
	if op == "GET /server" {
		return f.rescueRobot.RoundTrip(r)
	}
	if op == resetRescue {
		resp, err := f.rescueRobot.RoundTrip(r)
		if err != nil || f.faultAt != op {
			return resp, err
		}
		resp.Body.Close()
	} else {
		f.history = append(f.history, op)
		u, p, ok := r.BasicAuth()
		if !ok || u != "fixture-user" || p != "fixture-pass" || op != resetBootRead || r.URL.String() != "https://robot-ws.your-server.de/boot/101" {
			f.t.Error("unexpected request or authentication")
			return nil, fmt.Errorf("blocked")
		}
	}
	code, body := f.status, f.body
	if f.faultAt != op {
		data, err := json.Marshal(map[string]any{"boot": f.boot})
		if err != nil {
			return nil, err
		}
		code, body = 200, string(data)
	}
	if code == 0 {
		return nil, io.ErrUnexpectedEOF
	}
	headers := http.Header{"Content-Type": {"application/json"}}
	if code == 308 {
		headers.Set("Location", "https://robot-ws.your-server.de/reset/101")
	}
	return &http.Response{StatusCode: code, Status: fmt.Sprintf("%d %s", code, http.StatusText(code)), Header: headers, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func (f *resetFixture) invokeReset(target string, args ...string) (string, error) {
	t := f.t
	t.Helper()
	f.history = nil
	before := projectTree(t, f.trust)
	var in io.Reader = interact.AsTerminal(rejectPrompt{t})
	if slices.Contains(args, "--apply") {
		in = noTerminal()
	}
	out, err := f.command(in, false, append([]string{"hetzner", "host", "reset", target}, args...)...)
	if err != nil {
		out += "\n" + err.Error()
	}
	checkRescueOutput(t, out)
	if !maps.Equal(before, projectTree(t, f.trust)) {
		t.Error("trust changed")
	}
	if regexp.MustCompile(`autark8s hetzner host rescue \S+ --last\b`).MatchString(out) {
		t.Error("normal reset suggested rescue history")
	}
	if strings.Contains(out, "unknown flag: --apply") {
		t.Error("reset apply unavailable")
	}
	t.Logf("requests %v, success %t: %s", f.history, err == nil, out)
	return out, err
}

func (f *resetFixture) runReset(target string, success bool, args ...string) string {
	t := f.t
	t.Helper()
	out, err := f.invokeReset(target, args...)
	if (err == nil) != success {
		t.Errorf("want success %t", success)
	}
	return out
}

func (f *resetFixture) requestsExactly(want ...string) {
	f.t.Helper()
	if !slices.Equal(f.history, want) {
		f.t.Errorf("requests %v, want %v", f.history, want)
	}
}

func TestHetznerResetClear(t *testing.T) {
	for _, tc := range []struct {
		name, target string
		id           int
	}{
		{"bare", rescueIP, -1}, {"name", "node", 101}, {"address", rescueIP, 101}, {"without id", "node", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newResetFixture(t)
			if tc.id >= 0 {
				f.host("node", rescueIP, tc.id)
			}
			f.cancelled = tc.name == "address"
			out := f.runReset(tc.target, true)
			f.requestsExactly("GET /server", resetBootRead)
			keyReport(t, out, "101", regexp.QuoteMeta(rescueIP), "hardware reset", "interrupt|stop|disrupt|down", "no .*pending|no .*override|none|clear|inactive|nothing .*armed|no .*armed")
			if tc.id >= 0 {
				keyReport(t, out, "node")
			}
			if regexp.MustCompile(`(?i)will boot (from )?(the )?(disk|installed)|disks? (are |is )?bootable`).MatchString(out) {
				t.Error("claimed disk boot")
			}
			out = f.runReset(tc.target, true, "--apply")
			f.requestsExactly("GET /server", resetBootRead, resetRescue)
			keyReport(t, out, "reset", "accepted|requested", "(?s)boot.*(unverified|not (yet )?(verified|confirmed|checked)|unknown)|cannot confirm.*boot|verify.*boot")
		})
	}
}

func TestHetznerResetIdentity(t *testing.T) {
	for fault, reason := range map[string]string{
		"label": "unknown project host", "unknown": "no Robot server matches", "changed": "no Robot server matches",
		"stale": "provider_id and Robot address disagree", "moved": "provider_id and Robot address disagree",
		"ambiguous": "ambiguous address", "conflict": "multiple project hosts claim",
	} {
		t.Run(fault, func(t *testing.T) {
			f := newResetFixture(t)
			target := rescueIP
			switch fault {
			case "label":
				target = "old-one"
			case "unknown":
				target = "192.0.2.77"
			case "stale":
				f.host("node", rescueIP, 999)
			case "moved", "changed":
				f.host("node", "192.0.2.44", 101)
				if fault == "changed" {
					target = "node"
				}
			case "ambiguous":
				f.servers = append(f.servers, nameServer{777, rescueIP, "other"})
			case "conflict":
				f.host("node", rescueIP, 101)
				f.host("second", rescueIP, 0)
			}
			out := f.runReset(target, false, "--apply")
			f.requestsExactly("GET /server")
			keyReport(t, out, reason)
		})
	}
}

func TestHetznerResetPending(t *testing.T) {
	for _, mode := range []string{"rescue", "linux", "vnc", "windows"} {
		t.Run(mode, func(t *testing.T) {
			f := newResetFixture(t)
			f.runReset(rescueIP, true)
			f.requestsExactly("GET /server", resetBootRead)
			f.boot[mode] = resetMode(true)
			out := f.runReset(rescueIP, false, "--apply")
			f.requestsExactly("GET /server", resetBootRead)
			keyReport(t, out, mode, "pending|active|armed|scheduled|enabled|next boot")
		})
	}
}

func TestHetznerResetPendingPreview(t *testing.T) {
	f := newResetFixture(t)
	f.boot["linux"] = resetMode(true)
	out, _ := f.invokeReset(rescueIP)
	f.requestsExactly("GET /server", resetBootRead)
	keyReport(t, out, "101", regexp.QuoteMeta(rescueIP), "linux", "pending|active|armed|scheduled|enabled|next boot")
}

func TestHetznerResetNoOverride(t *testing.T) {
	for _, flag := range []string{"--force", "--off", "--reset", "--last"} {
		t.Run(flag, func(t *testing.T) {
			f := newResetFixture(t)
			f.boot["rescue"] = resetMode(true)
			out := f.runReset(rescueIP, false, "--apply", flag)
			f.requestsExactly()
			keyReport(t, out, flag, "unknown|invalid|unsupported|unrecognized")
		})
	}
}

func TestHetznerResetUncertainBoot(t *testing.T) {
	for _, mode := range []string{"rescue", "linux", "vnc", "windows"} {
		for _, fault := range []string{"wrong number", "wrong ip", "absent server_number", "absent server_ip", "absent active", "null active", "bad active"} {
			t.Run(mode+"/"+fault, func(t *testing.T) {
				f := newResetFixture(t)
				m := resetMode(false)
				f.boot[mode] = m
				switch fault {
				case "wrong number":
					m["server_number"] = 202
				case "wrong ip":
					m["server_ip"] = "203.0.113.11"
				case "null active":
					m["active"] = nil
				case "bad active":
					m["active"] = "false\x1b[31mraw-sentinel"
				default:
					delete(m, strings.TrimPrefix(fault, "absent "))
				}
				out := f.runReset(rescueIP, false, "--apply")
				f.requestsExactly("GET /server", resetBootRead)
				keyReport(t, out, "boot|"+mode, "invalid|missing|identity|mismatch|confirm|unknown|incomplete|match|ambiguous|expected|uncertain|malformed|decode|verify|unsafe|unreadable|unavailable")
			})
		}
	}
}

func TestHetznerResetBootFailure(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"lost", 0, ""}, {"denied", 401, `{"error":{"code":"UNAUTHORIZED","status":401,"message":"raw-sentinel\u001b[31m"}}`},
		{"broken", 200, `{"boot":"raw-sentinel"`}, {"absent", 200, `{"boot":{"windows":null}}`}, {"null", 200, `{"boot":{"rescue":null}}`},
		{"duplicate", 200, `{"boot":{"rescue":{"server_number":101,"server_ip":"198.51.100.10","active":true,"active":false}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newResetFixture(t)
			f.faultAt, f.status, f.body = resetBootRead, tc.status, tc.body
			out := f.runReset(rescueIP, false, "--apply")
			f.requestsExactly("GET /server", resetBootRead)
			keyReport(t, out, "boot|rescue|401|unauthorized|denied", "fail|error|invalid|missing|confirm|unknown|incomplete|ambiguous|duplicate|unexpected|uncertain|malformed|decode|verify|unsafe|unreadable|unavailable|401|unauthorized|denied|EOF")
		})
	}
}

func TestHetznerResetReply(t *testing.T) {
	for _, tc := range []struct {
		name         string
		status       int
		body, reason string
	}{
		{"rejected", 404, `{"error":{"code":"RESET_NOT_AVAILABLE","status":404,"message":"raw-sentinel\u001b[31m"}}`, "refus|reject|not available"},
		{"manual", 409, `{"error":{"code":"RESET_MANUAL_ACTIVE","status":409,"message":"raw-sentinel"}}`, "may still reboot|may .*reset|manual .*active"},
		{"provider failure", 500, `{"error":{"code":"RESET_FAILED","status":500,"message":"raw-sentinel"}}`, uncertainRescue},
		{"lost", 0, "", uncertainRescue}, {"redirect", 308, "", uncertainRescue},
		{"broken", 200, `{"reset":"raw-sentinel"`, uncertainRescue},
		{"wrong ip", 200, `{"reset":{"server_ip":"203.0.113.11","type":"hw"}}`, uncertainRescue},
		{"missing ip", 200, `{"reset":{"type":"hw"}}`, uncertainRescue},
		{"wrong number", 200, `{"reset":{"server_ip":"198.51.100.10","server_number":202,"type":"hw"}}`, uncertainRescue},
		{"wrong type", 200, `{"reset":{"server_ip":"198.51.100.10","type":"sw"}}`, uncertainRescue},
		{"missing type", 200, `{"reset":{"server_ip":"198.51.100.10"}}`, uncertainRescue},
		{"ambiguous", 200, `{"reset":{"server_ip":"198.51.100.10","type":"sw","type":"hw"}}`, uncertainRescue},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newResetFixture(t)
			f.faultAt, f.status, f.body = resetRescue, tc.status, tc.body
			out := f.runReset(rescueIP, false, "--apply")
			f.requestsExactly("GET /server", resetBootRead, resetRescue)
			keyReport(t, out, "reset", tc.reason)
		})
	}
}
