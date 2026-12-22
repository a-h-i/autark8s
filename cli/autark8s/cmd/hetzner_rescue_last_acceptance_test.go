// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const lastRescueRead = "GET /boot/101/rescue/last"
const lastBootTime = "2026-01-15 04:17:26"

type lastRescueFixture struct {
	*rescueRobot
	boot   string
	record map[string]any
	keys   []map[string]any
	fault  string
}

func lastFingerprint(label string) string {
	digest := sha256.Sum256([]byte("fictional host " + label))
	return base64.RawStdEncoding.EncodeToString(digest[:])
}

func newLastRescue(t *testing.T) *lastRescueFixture {
	t.Helper()
	f := &lastRescueFixture{rescueRobot: rescueProject(t)}
	var rows []map[string]any
	for _, spec := range []struct {
		algorithm string
		bits      int
	}{{"ED25519", 256}, {"RSA", 4096}, {"ECDSA", 256}} {
		key := map[string]any{"type": spec.algorithm, "size": spec.bits, "fingerprint": lastFingerprint(spec.algorithm)}
		f.keys = append(f.keys, key)
		rows = append(rows, map[string]any{"key": key})
	}
	f.record = map[string]any{"server_number": 101, "server_ip": rescueIP, "os": "linux", "active": false, "password": nil, "authorized_key": []string{}, "host_key": rows}
	f.boot = "unavailable"
	if pickRobotReplies(t) == observedReplies {
		f.boot = lastBootTime
		f.record["boot_time"] = lastBootTime
	}
	http.DefaultTransport = f
	return f
}

func (f *lastRescueFixture) RoundTrip(r *http.Request) (*http.Response, error) {
	op := r.Method + " " + r.URL.Path
	if op == "GET /server" {
		return f.rescueRobot.RoundTrip(r)
	}
	f.history = append(f.history, op)
	u, p, ok := r.BasicAuth()
	if op != lastRescueRead || r.URL.String() != "https://robot-ws.your-server.de/boot/101/rescue/last" || !ok || u != "fixture-user" || p != "fixture-pass" {
		f.t.Error("unexpected request or authentication")
		return nil, fmt.Errorf("blocked")
	}
	body, err := json.Marshal(map[string]any{"rescue": f.record, "extra": "raw-sentinel"})
	if err != nil {
		return nil, err
	}
	code := 200
	switch f.fault {
	case "lost":
		return nil, io.ErrUnexpectedEOF
	case "malformed":
		body = []byte(`{"rescue":"raw-sentinel"`)
	case "denied":
		code = 401
		body = []byte(`{"error":{"code":"UNAUTHORIZED","status":401,"message":"raw-sentinel\u001b[31m"}}`)
	}
	return &http.Response{StatusCode: code, Status: fmt.Sprintf("%d %s", code, http.StatusText(code)), Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(string(body))), Request: r}, nil
}

func (f *lastRescueFixture) read(target string, success bool) string {
	t := f.t
	t.Helper()
	out := f.invoke(success, target, "--last")
	if !slices.Equal(f.history, []string{"GET /server", lastRescueRead}) {
		t.Errorf("unexpected history %v", f.history)
	}
	if strings.Contains(out, "fixture-admin-data") || strings.Contains(out, lastFingerprint("admin")) {
		t.Fatal("admin data disclosed")
	}
	if !success {
		switch f.fault {
		case "denied":
			keyReport(t, out, "401|unauthorized|denied|authentication")
		case "lost", "malformed":
			keyReport(t, out, "failed|error|decode|invalid|unexpected|EOF|read|malformed|parse|request")
		default:
			keyReport(t, out, "match|different|identity|missing|confirm|wrong|invalid|expected|inconsistent|disagree")
		}
		noLastFingerprints(t, out)
	}
	return out
}

func noLastFingerprints(t *testing.T, out string) {
	t.Helper()
	for _, alg := range []string{"ED25519", "RSA", "ECDSA"} {
		if strings.Contains(out, lastFingerprint(alg)) {
			t.Error("unverified host fingerprint displayed")
		}
	}
}

func checkLastFingerprints(t *testing.T, out string) {
	t.Helper()
	for _, alg := range []string{"ED25519", "RSA", "ECDSA"} {
		fp := "SHA256:" + lastFingerprint(alg)
		if !strings.Contains(out, fp) || strings.Contains(out, fp+"=") {
			t.Errorf("missing canonical %s fingerprint", alg)
		}
		keyReport(t, out, alg+".*"+regexp.QuoteMeta(fp)+"|"+regexp.QuoteMeta(fp)+".*"+alg)
	}
}

func TestHetznerRescueLastHistory(t *testing.T) {
	eachRobotReplies(t, testRescueLastHistory)
}

func testRescueLastHistory(t *testing.T, replies robotReplies) {
	for _, target := range []string{rescueIP, "node"} {
		t.Run(target, func(t *testing.T) {
			f := newLastRescue(t)
			if target == "node" {
				f.host("node", rescueIP, 101)
				f.cancelled = true
			}
			out := f.read(target, true)
			keyReport(t, out, "last .*rescue|rescue.*last|historical", "101", regexp.QuoteMeta(rescueIP), "linux", "boot time: "+f.boot)
			if replies == documentedReplies && regexp.MustCompile(`\d{4}-\d\d-\d\d`).MatchString(out) {
				t.Error("invented boot time")
			}
			if regexp.MustCompile("(?i)" + lastBootTime + ` *(Z|UTC|GMT|[+-][0-9])|currently (running|booted)|trust established|host keys? (verified|trusted)`).MatchString(out) {
				t.Error("unsupported timezone, boot or trust claim")
			}
			checkLastFingerprints(t, out)
		})
	}
}

func TestHetznerRescueLastUnavailable(t *testing.T) {
	for _, field := range []string{"host_key", "empty keys"} {
		t.Run(field, func(t *testing.T) {
			f := newLastRescue(t)
			if field == "empty keys" {
				f.record["host_key"] = []any{}
			} else {
				delete(f.record, field)
			}
			out := f.read(rescueIP, true)
			missing := "unavailable|not (available|reported|provided|returned|recorded)|unknown|none|no "
			keyReport(t, out, "boot time: "+f.boot, "(key|fingerprint).*("+missing+")|("+missing+").*(key|fingerprint)")
			if strings.Contains(out, "SHA256:") {
				t.Error("invented host fingerprint")
			}
		})
	}
}

func TestHetznerRescueLastFlags(t *testing.T) {
	for _, flag := range []string{"--apply", "--reset", "--off"} {
		t.Run(flag, func(t *testing.T) {
			f := newLastRescue(t)
			out := f.invoke(false, rescueIP, "--last", flag)
			keyReport(t, out, "--last", flag, "cannot|together|exclusive|conflict|only|combine|incompatible|at most")
			if len(f.history) != 0 {
				t.Error("contacted Robot for conflicting flags")
			}
		})
	}
}

func TestHetznerRescueLastIdentity(t *testing.T) {
	for fault, reason := range map[string]string{
		"label": "unknown project host", "changed": "no Robot server matches",
		"stale": "provider_id and Robot address disagree", "moved": "provider_id and Robot address disagree",
		"ambiguous": "ambiguous address", "conflict": "multiple project hosts claim",
	} {
		t.Run(fault, func(t *testing.T) {
			f := newLastRescue(t)
			target := rescueIP
			switch fault {
			case "label":
				target = "old-one"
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
			out := f.invoke(false, target, "--last")
			keyReport(t, out, reason)
			if !slices.Equal(f.history, []string{"GET /server"}) {
				t.Errorf("requests %v, want only the server list", f.history)
			}
			noLastFingerprints(t, out)
		})
	}
}

func TestHetznerRescueLastFailure(t *testing.T) {
	for _, fault := range []string{"number", "ip", "absent number", "absent ip", "lost", "denied", "malformed"} {
		t.Run(fault, func(t *testing.T) {
			f := newLastRescue(t)
			f.fault = fault
			switch fault {
			case "number":
				f.record["server_number"] = 202
			case "ip":
				f.record["server_ip"] = "203.0.113.11"
			case "absent number":
				delete(f.record, "server_number")
			case "absent ip":
				delete(f.record, "server_ip")
			}
			f.read(rescueIP, false)
		})
	}
}

func TestHetznerRescueLastDisclosure(t *testing.T) {
	f := newLastRescue(t)
	f.record["password"] = "fixture-rescue-password"
	f.record["authorized_key"] = []any{map[string]any{"key": map[string]any{"name": "fixture-admin-data", "fingerprint": lastFingerprint("admin")}}}
	checkLastFingerprints(t, f.read(rescueIP, true))
}

func TestHetznerRescueLastControls(t *testing.T) {
	f := newLastRescue(t)
	f.keys[0]["type"] = "ED25519\x1b[31m"
	f.record["boot_time"] = lastBootTime + "\runsafe"
	before := projectTree(t, f.trust)
	out, err := f.command(noTerminal(), false, "hetzner", "host", "rescue", rescueIP, "--last")
	checkRescueOutput(t, out+fmt.Sprint(err))
	if !maps.Equal(before, projectTree(t, f.trust)) {
		t.Error("SSH trust changed")
	}
	if !slices.Equal(f.history, []string{"GET /server", lastRescueRead}) {
		t.Error("expected a single history lookup")
	}
}

func TestHetznerRescueLastFollowUp(t *testing.T) {
	f := readyRescue(t)
	f.reverseKeys = true
	out := f.invoke(true, rescueIP, "--reset", "--apply")
	f.expect(activateRescue, resetRescue)
	keyReport(t, out, "autark8s hetzner host rescue "+regexp.QuoteMeta(rescueIP)+" --last")
}
