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
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
)

const (
	rescueIP        = "198.51.100.10"
	activateRescue  = "POST /boot/101/rescue"
	cancelRescue    = "DELETE /boot/101/rescue"
	resetRescue     = "POST /reset/101"
	uncertainRescue = "uncertain|unknown|may (have|be)|could not confirm|cannot confirm|unconfirmed|not confirmed|check .*robot|verify .*robot"
	rejectedRescue  = "reject|refus|denied|invalid.input|400|bad request"
)

type rescueRobot struct {
	*robotKeyStore
	history                []string
	activation             map[string]any
	failAt, failure, trust string
	cancelled, reverseKeys bool
}

func rescueProject(t *testing.T, admins ...robotKeyFixture) *rescueRobot {
	t.Helper()
	project := keyProject(t, admins...)
	f := &rescueRobot{robotKeyStore: project, trust: filepath.Join(os.Getenv("HOME"), ".ssh")}
	f.t.Setenv("REJECT_HOST_KEY", "yes")
	writeFile(t, filepath.Join(f.trust, "known_hosts"), "fixture trust\n")
	f.stored = slices.Clone(admins)
	for i := range f.stored {
		f.stored[i].name = "old-" + f.stored[i].name
	}
	http.DefaultTransport = f
	return f
}

func readyRescue(t *testing.T) *rescueRobot {
	t.Helper()
	a := makeRobotKey(t, "ada", "ed25519", 256)
	b := makeRobotKey(t, "ben", "rsa", 2048)
	f := rescueProject(t, a, b)
	f.stored = append(f.stored, makeRobotKey(t, "ben", "ed25519", 256))
	// Robot documents neither array's entries. The live one wraps each key and lists no host keys yet.
	f.activation = map[string]any{"server_number": 101, "server_ip": rescueIP, "os": "linux", "active": true,
		"authorized_key": rescueKeyEntries(b.fp, a.fp), "host_key": []any{},
		"password": "fixture-rescue-password", "extra": "raw-sentinel\x1b[31m"}
	return f
}

func rescueKeyEntries(fingerprints ...string) []any {
	var entries []any
	for _, fp := range fingerprints {
		entries = append(entries, map[string]any{"key": map[string]any{"name": "raw-sentinel", "fingerprint": fp, "type": "ED25519", "size": 256, "created_at": "2026-01-15 04:17:26"}})
	}
	return entries
}

func (f *rescueRobot) RoundTrip(r *http.Request) (*http.Response, error) {
	op := r.Method + " " + r.URL.Path
	f.history = append(f.history, op)
	user, pass, ok := r.BasicAuth()
	if !ok || user != "fixture-user" || pass != "fixture-pass" || r.URL.String() != "https://robot-ws.your-server.de"+r.URL.Path {
		f.t.Error("unexpected Robot URL or authentication")
		return nil, fmt.Errorf("blocked")
	}
	reply := func(code int, body string) (*http.Response, error) {
		return &http.Response{StatusCode: code, Status: fmt.Sprintf("%d %s", code, http.StatusText(code)), Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
	switch op {
	case "GET /server":
		var rows []string
		for _, s := range f.servers {
			row := s.response()
			if f.cancelled && s.id == 101 {
				row = strings.Replace(row, "false", "true", 1)
			}
			rows = append(rows, row)
		}
		return reply(200, "["+strings.Join(rows, ",")+"]")
	case "GET /key":
		return f.robotKeyStore.RoundTrip(r)
	case activateRescue:
		want := []string{}
		for _, k := range f.admins {
			want = append(want, k.fp)
		}
		if err := r.ParseForm(); err != nil {
			f.t.Fatal(err)
		}
		got := r.PostForm["authorized_key[]"]
		if f.reverseKeys && len(got) == 2 {
			f.activation["authorized_key"] = rescueKeyEntries(got[1], got[0])
		}
		slices.Sort(got)
		slices.Sort(want)
		if len(r.PostForm) != 2 || !slices.Equal(r.PostForm["os"], []string{"linux"}) || !slices.Equal(got, want) {
			f.t.Error("expected Linux and exactly the project admin fingerprints")
		}
	case resetRescue:
		if r.ParseForm() != nil || len(r.PostForm) != 1 || !slices.Equal(r.PostForm["type"], []string{"hw"}) {
			f.t.Error("expected hardware reset")
		}
	case cancelRescue:
	default:
		f.t.Errorf("unexpected request %s", op)
		return nil, fmt.Errorf("blocked")
	}
	if op == f.failAt {
		if f.failure == "lost" {
			return nil, io.ErrUnexpectedEOF
		}
		return reply(400, `{"error":{"status":400,"code":"INVALID_INPUT","message":"raw-sentinel\u001b[31m"}}`)
	}
	switch op {
	case resetRescue:
		return reply(200, `{"reset":{"server_ip":"198.51.100.10","type":"hw"}}`)
	case cancelRescue:
		return reply(200, `{"rescue":{"server_number":101,"server_ip":"198.51.100.10","active":false,"password":null,"authorized_key":[],"host_key":[]}}`)
	}
	body, err := json.Marshal(map[string]any{"rescue": f.activation})
	if err != nil {
		f.t.Fatal(err)
	}
	return reply(200, string(body))
}

func (f *rescueRobot) invoke(success bool, args ...string) string {
	t := f.t
	t.Helper()
	before := projectTree(t, f.trust)
	var in io.Reader = interact.AsTerminal(rejectPrompt{t})
	if slices.Contains(args, "--apply") {
		in = noTerminal()
	}
	out, err := f.command(in, false, append([]string{"hetzner", "host", "rescue"}, args...)...)
	if err != nil {
		out += "\n" + err.Error()
	}
	if !maps.Equal(before, projectTree(t, f.trust)) {
		t.Error("SSH trust changed")
	}
	checkRescueOutput(t, out)
	if strings.Contains(out, "unknown flag: --apply") || strings.Contains(out, "unknown flag: --reset") || strings.Contains(out, "unknown flag: --off") {
		t.Error("rescue mode unavailable")
	}
	t.Logf("requests %v, success %t: %s", f.history, err == nil, out)
	if (err == nil) != success {
		t.Errorf("want success %t", success)
	}
	return out
}

func (f *rescueRobot) expect(writes ...string) {
	f.t.Helper()
	i := 0
	for i < len(f.history) && strings.HasPrefix(f.history[i], "GET ") {
		i++
	}
	if !slices.Equal(f.history[i:], writes) {
		f.t.Errorf("history %v, expected writes %v after reads", f.history, writes)
	}
	if len(writes) > 0 && !slices.Contains(f.history[:i], "GET /server") {
		f.t.Error("no server lookup before write")
	}
	if len(writes) > 0 && writes[0] == activateRescue && !slices.Contains(f.history[:i], "GET /key") {
		f.t.Error("no key lookup before activation")
	}
}

func TestHetznerRescuePreview(t *testing.T) {
	for _, tc := range []struct {
		target, flag, action string
		id                   int
	}{
		{rescueIP, "", "linux.*next|next.*linux", -1}, {"node", "--reset", "hardware reset", 101}, {rescueIP, "--off", "cancel|deactivat|disable|turn off", 101}, {"node", "", "linux", 0},
	} {
		t.Run(tc.target+tc.flag, func(t *testing.T) {
			f := readyRescue(t)
			f.cancelled = true
			if tc.id >= 0 {
				f.host("node", rescueIP, tc.id)
			}
			args := []string{tc.target}
			if tc.flag != "" {
				args = append(args, tc.flag)
			}
			out := f.invoke(true, args...)
			f.expect()
			keyReport(t, out, "101", regexp.QuoteMeta(rescueIP), "(?s)"+tc.action)
			if tc.id >= 0 {
				keyReport(t, out, "node")
			}
			if tc.flag == "--reset" {
				keyReport(t, out, "stop|interrupt|disrupt|down", "linux")
			}
		})
	}
}

func TestHetznerRescueFlags(t *testing.T) {
	for _, args := range [][]string{{"--reset", "--off"}, {"--reset", "--confirm", "node"}} {
		t.Run(args[1], func(t *testing.T) {
			f := readyRescue(t)
			f.host("node", rescueIP, 101)
			out := f.invoke(false, append([]string{"node", "--apply"}, args...)...)
			f.expect()
			keyReport(t, out, args[1], "unknown flag|together|exclusive|cannot|at most one|conflict|only one")
		})
	}
}

func TestHetznerRescueIdentity(t *testing.T) {
	for _, tc := range []struct{ name, target, reason string }{
		{"label", "old-one", "unknown|not found|no .*host|not .*project"},
		{"unknown", "192.0.2.77", "unknown|not found|no .*server|no .*match"},
		{"ambiguous", rescueIP, "multiple|ambiguous|more than one|duplicate"},
		{"conflict", rescueIP, "multiple|ambiguous|duplicate|conflict|same"},
		{"stale", rescueIP, "999|stale|mismatch|disagree|provider"},
		{"changed", "node", "address|mismatch|disagree|198.51.100.10"},
		{"moved", rescueIP, "address|mismatch|disagree|198.51.100.10"},
	} {
		for _, mode := range []string{"preview", "reset", "off"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				f := readyRescue(t)
				switch tc.name {
				case "ambiguous":
					f.servers = append(f.servers, nameServer{777, rescueIP, "duplicate"})
				case "conflict":
					f.host("node", rescueIP, 101)
					f.host("second", rescueIP, 0)
				case "stale":
					f.host("node", rescueIP, 999)
				case "changed", "moved":
					f.host("node", "192.0.2.44", 101)
				}
				args := []string{tc.target}
				if mode != "preview" {
					args = append(args, "--"+mode, "--apply")
				}
				out := f.invoke(false, args...)
				f.expect()
				keyReport(t, out, tc.reason)
			})
		}
	}
}

func TestHetznerRescueAdmins(t *testing.T) {
	a := makeRobotKey(t, "ada", "ed25519", 256)
	b := makeRobotKey(t, "ben", "ed25519", 256)
	weak := makeRobotKey(t, "weak", "rsa", 1024)
	for _, tc := range []struct{ name, data, reason string }{
		{"none", "", "no .*ssh|no .*key|at least one"}, {"duplicate", a.data, "duplicate|same|also|shared|already"},
		{"invalid", "ssh-ed25519 invalid-sentinel", "invalid|parse|malformed|base64|not a"},
		{"weak", weak.data, "1024|2048"}, {"comment", b.data + " comment", "comment|trailing"},
	} {
		for _, apply := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/apply=%t", tc.name, apply), func(t *testing.T) {
				var f *rescueRobot
				if tc.data == "" {
					f = rescueProject(t)
				} else {
					f = rescueProject(t, a, b)
					writeFile(t, "autark8s.yaml", strings.Replace(projectFile(t, f.root), b.data, tc.data, 1))
					if _, err := run(t, "admin", "check", "--ssh"); err == nil {
						t.Fatal("invalid fixture passed admin check")
					}
				}
				args := []string{rescueIP}
				if apply {
					args = append(args, "--apply", "--reset")
				}
				out := f.invoke(false, args...)
				if len(f.history) != 0 {
					t.Error("contacted Robot with invalid admins")
				}
				keyReport(t, out, tc.reason)
				if tc.data != "" {
					keyReport(t, out, "ben")
				}
			})
		}
	}
}

func TestHetznerRescueInventory(t *testing.T) {
	for _, fault := range []string{"missing", "denied", "broken", "partial"} {
		for _, apply := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/apply=%t", fault, apply), func(t *testing.T) {
				f := readyRescue(t)
				f.fault = fault
				if fault == "missing" {
					f.stored = slices.Delete(f.stored, 1, 2)
				}
				args := []string{rescueIP}
				if apply {
					args = append(args, "--apply", "--reset")
				}
				out := f.invoke(false, args...)
				f.expect()
				if !slices.Contains(f.history, "GET /key") {
					t.Error("missing key lookup")
				}
				if fault == "missing" {
					keyReport(t, out, "autark8s hetzner keys --apply")
				} else {
					keyReport(t, out, "key", "denied|401|unauthorized|decode|malformed|invalid|incomplete|missing|fingerprint|parse|unexpected|json|authentication")
				}
			})
		}
	}
}

func TestHetznerRescueOff(t *testing.T) {
	for _, fault := range []string{"success", "lost"} {
		t.Run(fault, func(t *testing.T) {
			f := rescueProject(t)
			if fault == "lost" {
				f.failAt = cancelRescue
				f.failure = fault
			}
			out := f.invoke(fault == "success", rescueIP, "--off", "--apply")
			f.expect(cancelRescue)
			if slices.Contains(f.history, "GET /key") {
				t.Error("cancellation looked up keys")
			}
			keyReport(t, out, "rescue")
			if fault == "lost" {
				keyReport(t, out, uncertainRescue)
			} else {
				keyReport(t, out, "cancel|off|deactivat|disabled")
			}
		})
	}
}

func TestHetznerRescueActivation(t *testing.T) {
	for _, mode := range []string{"enable", "reset", "rejected", "lost"} {
		t.Run(mode, func(t *testing.T) {
			f := readyRescue(t)
			f.host("node", rescueIP, 101)
			f.reverseKeys = true
			args := []string{"node", "--apply"}
			writes := []string{activateRescue}
			if mode != "enable" {
				args = append(args, "--reset")
				writes = append(writes, resetRescue)
			}
			if mode == "lost" || mode == "rejected" {
				f.failAt = resetRescue
				f.failure = mode
			}
			out := f.invoke(f.failAt == "", args...)
			f.expect(writes...)
			keyReport(t, out, "rescue", "host keys missing.*verify through the console", "activated|enabled|active|scheduled|armed|set up|configured")
			switch mode {
			case "enable":
				keyReport(t, out, "next boot|next reboot|next restart")
			case "reset":
				keyReport(t, out, "reset", "accepted|requested", "(?s)boot.*(unverified|not (yet )?(verified|confirmed|checked)|unknown)|cannot confirm.*boot|verify.*boot")
			case "rejected":
				keyReport(t, out, "reset", rejectedRescue)
			case "lost":
				keyReport(t, out, "reset", uncertainRescue)
			}
		})
	}
}

func TestHetznerRescueUnsafeActivation(t *testing.T) {
	for _, fault := range []string{"rejected", "lost", "wrong number", "wrong ip", "inactive", "wrong os", "absent server_number", "absent server_ip", "absent os", "absent active", "absent authorized_key", "empty", "missing", "extra", "substitution"} {
		t.Run(fault, func(t *testing.T) {
			f := readyRescue(t)
			a := f.activation
			keys := a["authorized_key"].([]any)
			switch fault {
			case "rejected", "lost":
				f.failAt = activateRescue
				f.failure = fault
			case "wrong number":
				a["server_number"] = 202
			case "wrong ip":
				a["server_ip"] = "203.0.113.11"
			case "inactive":
				a["active"] = false
			case "wrong os":
				a["os"] = "freebsd"
			case "empty":
				a["authorized_key"] = []any{}
			case "missing":
				a["authorized_key"] = keys[:1]
			case "extra":
				a["authorized_key"] = append(keys, rescueKeyEntries(f.stored[2].fp)...)
			case "substitution":
				a["authorized_key"] = append(keys[:1], rescueKeyEntries(f.stored[2].fp)...)
			default:
				delete(a, strings.TrimPrefix(fault, "absent "))
			}
			out := f.invoke(false, rescueIP, "--reset", "--apply")
			f.expect(activateRescue)
			keyReport(t, out, "rescue|activat", "reset")
			if fault == "rejected" {
				keyReport(t, out, rejectedRescue)
			} else {
				keyReport(t, out, uncertainRescue, "check|verify|inspect|review")
			}
		})
	}
}

func TestHetznerRescueTerminalSafety(t *testing.T) {
	f := readyRescue(t)
	f.activation["host_key"] = []string{"SHA256:fixture\x1b[31m\runsafe"}
	before := projectTree(t, f.trust)
	out, err := f.command(noTerminal(), false, "hetzner", "host", "rescue", rescueIP, "--apply")
	f.expect(activateRescue)
	if !maps.Equal(before, projectTree(t, f.trust)) {
		t.Error("trust changed")
	}
	checkRescueOutput(t, out+fmt.Sprint(err))
}

func checkRescueOutput(t *testing.T, out string) {
	t.Helper()
	if strings.Contains(out, "fixture-rescue-password") || strings.Contains(out, "raw-sentinel") || strings.IndexFunc(out, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) >= 0 {
		t.Fatal("unsafe Robot output")
	}
}
