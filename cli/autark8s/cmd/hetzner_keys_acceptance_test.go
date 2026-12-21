// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
)

type robotKeyFixture struct {
	name, data, fp, kind string
	bits                 int
}

func makeRobotKey(t *testing.T, name, kind string, bits int) robotKeyFixture {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen is unavailable")
	}
	path := filepath.Join(t.TempDir(), "fixture")
	if err := exec.Command("ssh-keygen", "-q", "-t", kind, "-b", fmt.Sprint(bits), "-N", "", "-C", "", "-f", path).Run(); err != nil {
		t.Fatal(err)
	}
	pub, err := os.ReadFile(path + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	info, err := exec.Command("ssh-keygen", "-E", "md5", "-lf", path+".pub").Output()
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(info))
	if fields[0] != fmt.Sprint(bits) {
		t.Fatal("wrong fixture size")
	}
	return robotKeyFixture{name, strings.TrimSpace(string(pub)), strings.TrimPrefix(fields[1], "MD5:"), strings.ToUpper(kind), bits}
}

func (k robotKeyFixture) row() string {
	return fmt.Sprintf(`{"key":{"name":%q,"fingerprint":%q,"data":%q,"type":%q,"size":%d}}`, k.name, k.fp, k.data, k.kind, k.bits)
}

type robotKeyStore struct {
	*robotNames
	admins, stored []robotKeyFixture
	requests       []string
	fault          string
}

func keyProject(t *testing.T, admins ...robotKeyFixture) *robotKeyStore {
	t.Helper()
	f := &robotKeyStore{robotNames: newRobotNames(t), admins: admins}
	http.DefaultTransport = f
	t.Setenv("AUTARK8S_PROJECT", f.root)
	if err := os.RemoveAll(filepath.Join(f.root, "topology/hosts")); err != nil {
		t.Fatal(err)
	}
	for _, k := range admins {
		if _, err := run(t, "admin", "add", k.name, "--ssh", k.data+" fixture-comment"); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(projectFile(t, f.root), k.data) || strings.Contains(projectFile(t, f.root), "fixture-comment") {
			t.Fatal("admin add did not store the bare public key")
		}
	}
	account := "accounts/hetzner-robot.sops.yaml"
	saved := filepath.Join(t.TempDir(), "account")
	if err := os.Rename(account, saved); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "admin", "add", "cy", "--age", testAgeRecipient(t)); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(saved, account); err != nil {
		t.Fatal(err)
	}
	if out, err := run(t, "admin", "check", "--ssh"); err != nil {
		t.Fatalf("invalid fixture: %s %v", out, err)
	}
	return f
}

func (f *robotKeyStore) list() string {
	var rows []string
	for _, k := range f.stored {
		rows = append(rows, k.row())
	}
	return "[" + strings.Join(rows, ",") + "]"
}

func (f *robotKeyStore) RoundTrip(r *http.Request) (*http.Response, error) {
	user, pass, ok := r.BasicAuth()
	if !ok || user != "fixture-user" || pass != "fixture-pass" || r.URL.String() != "https://robot-ws.your-server.de/key" {
		f.t.Error("expected authenticated Robot /key request")
		return nil, fmt.Errorf("unexpected request")
	}
	reply := func(code int, body string) (*http.Response, error) {
		return &http.Response{StatusCode: code, Status: fmt.Sprintf("%d %s", code, http.StatusText(code)), Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
	if r.Method == "GET" {
		f.requests = append(f.requests, "GET")
		switch f.fault {
		case "denied":
			return reply(401, `{"error":{"status":401,"code":"UNAUTHORIZED","message":"raw-sentinel"}}`)
		case "broken":
			return reply(200, `[{"raw-sentinel":`)
		case "partial":
			return reply(200, `[`+f.admins[0].row()+`,{"key":{"name":"raw-sentinel"}}]`)
		}
		if len(f.stored) == 0 {
			return reply(404, `{"error":{"status":404,"code":"NOT_FOUND","message":"No keys found"}}`)
		}
		return reply(200, f.list())
	}
	if r.Method != "POST" || r.ParseForm() != nil || len(r.PostForm) != 2 || len(r.PostForm["name"]) != 1 || len(r.PostForm["data"]) != 1 {
		f.t.Error("expected only name and data form fields")
		return nil, fmt.Errorf("unexpected write")
	}
	for _, k := range f.admins {
		if k.name != r.PostForm.Get("name") || k.data != r.PostForm.Get("data") {
			continue
		}
		f.requests = append(f.requests, k.name)
		if len(f.requests) == 3 || f.fault == "collision" {
			switch f.fault {
			case "reject", "collision":
				return reply(400, `{"error":{"status":400,"code":"INVALID_INPUT","message":"raw-sentinel"}}`)
			case "wrong":
				return reply(201, f.stored[0].row())
			case "missing":
				return reply(201, `{"key":{"name":"raw-sentinel"}}`)
			case "lost":
				f.stored = append(f.stored, k)
				return nil, io.ErrUnexpectedEOF
			}
		}
		f.stored = append(f.stored, k)
		return reply(201, k.row())
	}
	f.t.Error("posted an unexpected name or key")
	return nil, fmt.Errorf("unknown key")
}

func (f *robotKeyStore) keys(apply, success bool, want ...string) string {
	t := f.t
	t.Helper()
	out := f.runKeys(apply, success)
	if !slices.Equal(f.requests, want) {
		t.Fatalf("requests %v, want %v: %s", f.requests, want, out)
	}
	return out
}

func (f *robotKeyStore) runKeys(apply, success bool) string {
	t := f.t
	t.Helper()
	args := []string{"hetzner", "keys"}
	var in io.Reader = interact.AsTerminal(rejectPrompt{t})
	if apply {
		in = noTerminal()
		args = append(args, "--apply")
	}
	f.requests = nil
	out, err := f.command(in, false, args...)
	if err != nil {
		out += "\n" + err.Error()
	}
	if strings.Contains(out, "raw-sentinel") || strings.Contains(out, "fixture-comment") || strings.Contains(out, "invalid-sentinel") {
		t.Fatal("raw response or key exposed")
	}
	for _, k := range slices.Concat(f.admins, f.stored) {
		if strings.Contains(out, strings.Fields(k.data)[1]) {
			t.Fatal("key data exposed")
		}
	}
	if (err == nil) != success {
		t.Fatalf("requests %v, success %t, want %t: %s", f.requests, err == nil, success, out)
	}
	return out
}

func keyReport(t *testing.T, out string, patterns ...string) {
	t.Helper()
	for _, pattern := range patterns {
		if !regexp.MustCompile("(?i)" + pattern).MatchString(out) {
			t.Errorf("missing %q in %s", pattern, out)
		}
	}
}

func TestHetznerKeysCompare(t *testing.T) {
	ada := makeRobotKey(t, "ada", "ed25519", 256)
	ben := makeRobotKey(t, "ben", "ed25519", 256)
	other := makeRobotKey(t, "ben", "ed25519", 256)
	f := keyProject(t, ada, ben)
	ada.name = "old-label"
	f.stored = []robotKeyFixture{ada, other}
	out := f.keys(false, true, "GET")
	missing := "missing|to add|would add"
	only := "robot.only|only (in|on) robot|extra"
	keyReport(t, out, fmt.Sprintf("(?s)(%s).*%s.*(%s).*%s|(%s).*%s.*(%s).*%s", missing, ben.fp, only, other.fp, only, other.fp, missing, ben.fp))
	if strings.Count(strings.ToLower(out), "ben") < 2 {
		t.Error("both differences must identify Ben")
	}
	if strings.Contains(out, ada.fp) || strings.Contains(out, "old-label") {
		t.Error("matching fingerprint reported as a difference")
	}
	f.fault = "collision"
	keyReport(t, f.keys(true, false, "GET", "ben"), "ben", "400|invalid.input|reject|refus")
	f.fault = ""
	f.keys(true, true, "GET", "ben")
	f.keys(true, true, "GET")
}

func TestHetznerKeysEmpty(t *testing.T) {
	ada := makeRobotKey(t, "ada", "rsa", 2048)
	f := keyProject(t, ada)
	out := f.keys(false, true, "GET")
	keyReport(t, out, "ada", ada.fp)
	if regexp.MustCompile(`\bcy\b`).MatchString(out) {
		t.Error("included admin without SSH key")
	}
	f.keys(true, true, "GET", "ada")
	keyReport(t, f.keys(true, true, "GET"), "nothing|no (missing|changes|keys to add)|up.to.date|already|0 missing|all .*present")
}

func TestHetznerKeysLocalRefusal(t *testing.T) {
	ada := makeRobotKey(t, "ada", "ed25519", 256)
	ben := makeRobotKey(t, "ben", "ed25519", 256)
	weak := makeRobotKey(t, "ben", "rsa", 1024)
	for _, tc := range []struct{ name, data, reason string }{
		{"none", "", "no .*ssh|no .*keys|at least one"},
		{"duplicate", ada.data, "duplicate|same|also|shared|already"},
		{"comment", ben.data + " fixture-comment", "comment|trailing"},
		{"invalid", "ssh-ed25519 invalid-sentinel", "invalid|parse|not a|malformed|base64"},
		{"type", "ssh-dss invalid-sentinel", "kind|type|unsupported|ssh-dss"},
		{"weak", weak.data, "2048|1024"},
	} {
		for _, apply := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/apply=%t", tc.name, apply), func(t *testing.T) {
				var f *robotKeyStore
				if tc.data == "" {
					f = keyProject(t)
				} else {
					f = keyProject(t, ada, ben)
					f.stored = []robotKeyFixture{weak}
					writeFile(t, "autark8s.yaml", strings.Replace(projectFile(t, f.root), ben.data, tc.data, 1))
					if out, err := run(t, "admin", "check", "--ssh"); err == nil || !strings.Contains(out, "ben") {
						t.Fatalf("admin check missed bad fixture: %s %v", out, err)
					}
				}
				out := f.keys(apply, false)
				keyReport(t, out, tc.reason)
				if tc.data != "" {
					keyReport(t, out, "ben")
				}
			})
		}
	}
}

func TestHetznerKeysListFailure(t *testing.T) {
	ada := makeRobotKey(t, "ada", "ed25519", 256)
	ben := makeRobotKey(t, "ben", "ed25519", 256)
	for fault, reason := range map[string]string{"denied": "401|unauthorized|denied", "broken": "json|decode|malformed|invalid|unexpected", "partial": "fingerprint|incomplete|invalid|missing"} {
		t.Run(fault, func(t *testing.T) {
			f := keyProject(t, ada, ben)
			f.fault = fault
			keyReport(t, f.keys(true, false, "GET"), reason)
		})
	}
}

func TestHetznerKeysRecovery(t *testing.T) {
	ada := makeRobotKey(t, "ada", "ed25519", 256)
	ben := makeRobotKey(t, "ben", "ed25519", 256)
	dee := makeRobotKey(t, "dee", "ed25519", 256)
	for _, fault := range []string{"reject", "wrong", "missing", "lost"} {
		t.Run(fault, func(t *testing.T) {
			f := keyProject(t, ada, ben, dee)
			f.fault = fault
			out := f.runKeys(true, false)
			if len(f.requests) != 3 || f.requests[0] != "GET" || slices.Contains(f.requests[1:], "GET") || f.requests[1] == f.requests[2] {
				t.Fatalf("expected a list and two distinct additions, got %v: %s", f.requests, out)
			}
			first, second := f.requests[1], f.requests[2]
			var third string
			for _, k := range f.admins {
				if k.name != first && k.name != second {
					third = k.name
				}
			}
			status := func(name, pattern string) {
				keyReport(t, out, fmt.Sprintf("(%s).*%s|%s.*(%s)", pattern, name, name, pattern))
			}
			status(first, "added|confirmed|created")
			status(third, "unattempted|not attempted|skipped|remaining|pending|not tried")
			if fault == "reject" {
				status(second, "failed|rejected|400|invalid.input")
			} else {
				status(second, "uncertain|unknown|unconfirmed|not confirm|could not confirm|cannot confirm|verify")
			}
			f.fault = ""
			if fault == "lost" {
				f.keys(true, true, "GET", third)
			} else {
				retry := f.runKeys(true, true)
				if len(f.requests) != 3 || f.requests[0] != "GET" || !slices.Contains(f.requests, second) || !slices.Contains(f.requests, third) {
					t.Fatalf("expected only %s and %s after listing, got %v: %s", second, third, f.requests, retry)
				}
			}
			f.keys(true, true, "GET")
		})
	}
}

func TestHetznerKeysScriptTransition(t *testing.T) {
	script, err := filepath.Abs("../../../autark8s-tools/bin/autark8s-robot")
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"bash", "yq", "jq", "ssh-keygen"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is unavailable", tool)
		}
	}
	ada := makeRobotKey(t, "ada", "ed25519", 256)
	f := keyProject(t, ada)
	t.Setenv("AUTARK8S_PROJECT", f.root)
	log := filepath.Join(t.TempDir(), "requests")
	t.Setenv("ROBOT_LOG", log)
	stubTool(t, "curl", `#!/usr/bin/env bash
cat >/dev/null
printf '%s\n' "$*" >>"$ROBOT_LOG"
case "${*: -1}" in
	https://robot-ws.your-server.de/key)
		if [[ $* == *--data-urlencode* ]]; then
			printf '{"key":{}}\n201'
		else
			printf '%s\n200' "$ROBOT_KEYS"
		fi ;;
	https://robot-ws.your-server.de/server)
		printf '[{"server":{"server_number":202,"server_ip":"203.0.113.11","server_name":"","cancelled":false,"status":"ready"}}]\n200' ;;
	https://robot-ws.your-server.de/boot/202/rescue)
		printf '{"rescue":{"server_number":202,"active":true,"password":"raw-sentinel","host_key":[]}}\n200' ;;
	https://robot-ws.your-server.de/vswitch) printf '[]\n200' ;;
	*) exit 1 ;;
esac
`)
	invoke := func(t *testing.T, args ...string) (string, string, bool) {
		t.Helper()
		writeFile(t, log, "")
		t.Setenv("ROBOT_KEYS", f.list())
		raw, err := exec.Command(script, args...).CombinedOutput()
		requests, e := os.ReadFile(log)
		if e != nil {
			t.Fatal(e)
		}
		out := string(raw)
		if strings.Contains(out, "raw-sentinel") || strings.Contains(out, "fixture-user") || strings.Contains(out, "fixture-pass") || strings.Contains(out, strings.Fields(ada.data)[1]) {
			t.Fatal("script disclosed fixture data")
		}
		return out, string(requests), err == nil
	}
	t.Run("help", func(t *testing.T) {
		out, _, _ := invoke(t, "--help")
		keyReport(t, out, "host rescue", "vswitch list", "vswitch sync")
		if regexp.MustCompile(`(^|[| ])keys([ \n]|$)`).MatchString(out) {
			t.Errorf("keys still advertised: %s", out)
		}
	})
	t.Run("removed", func(t *testing.T) {
		out, log, ok := invoke(t, "keys", "--apply")
		if ok || strings.Contains(log, "--data-urlencode") || strings.Contains(log, "DELETE") {
			t.Fatal("script accepted keys or wrote to Robot")
		}
		keyReport(t, out, "usage|unknown|removed|autark8s hetzner keys")
	})
	t.Run("vswitch", func(t *testing.T) {
		out, log, ok := invoke(t, "vswitch", "list")
		if !ok || !strings.Contains(log, "/vswitch") {
			t.Fatalf("vSwitch list failed: %s", out)
		}
	})
	t.Run("missing", func(t *testing.T) {
		out, log, ok := invoke(t, "host", "rescue", "203.0.113.11")
		if ok || strings.Contains(log, "/boot/") || !strings.Contains(log, "/key") {
			t.Fatalf("expected refusal before rescue: %s", out)
		}
		keyReport(t, out, "ada", "autark8s hetzner keys --apply")
	})
	t.Run("present", func(t *testing.T) {
		f.stored = []robotKeyFixture{ada}
		out, log, ok := invoke(t, "host", "rescue", "203.0.113.11")
		if !ok || !strings.Contains(log, "authorized_key[]="+ada.fp) || strings.Count(log, "/boot/202/rescue") != 1 || strings.Contains(log, "/reset/") {
			t.Fatalf("expected rescue with Ada and no reset: %s", out)
		}
	})
}
