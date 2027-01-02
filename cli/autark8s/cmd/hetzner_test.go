// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

type robotFailure struct {
	code  int
	calls int
}

func (f *robotFailure) RoundTrip(req *http.Request) (*http.Response, error) {
	f.calls++
	if f.calls > 1 {
		return nil, fmt.Errorf("unexpected retry")
	}
	return &http.Response{StatusCode: f.code, Header: http.Header{"Location": {"https://robot-ws.your-server.de/fixture-pass"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"fixture-pass"}}`)), Request: req}, nil
}

func TestRobotRefusesInvalidInventoryAndRedirects(t *testing.T) {
	for _, code := range []int{200, 302, 403} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			f := newRobotReads(t)
			failure := &robotFailure{code: code}
			http.DefaultTransport = failure
			out, err := f.query(nil, "list")
			if failure.calls != 1 || err == nil || !strings.Contains(err.Error(), "Robot") || out != "" {
				t.Fatalf("requests %d, output %q, error %v", failure.calls, out, err)
			}
		})
	}
}

func TestRobotProjectSOPSAndWorkstationSSH(t *testing.T) {
	f := newRobotReads(t)
	f.rescueID = 101
	t.Chdir(t.TempDir())
	bin := t.TempDir()
	for name, script := range map[string]string{
		"sops": `[ "$PWD" = "$PROJECT" ] || exit 1
echo '{"username":"fixture-user","password":"fixture-pass"}'`,
		"ssh": "exit 1",
	} {
		tooltest.WriteProgram(t, filepath.Join(bin, name), "#!/bin/sh\n"+script+"\n")
	}
	t.Setenv("PROJECT", f.root)
	t.Setenv("PINNED", bin)
	t.Setenv("MISE_RECORD", filepath.Join(t.TempDir(), "calls"))
	stubTool(t, "sops", "#!/bin/sh\nexit 1\n")
	stubTool(t, "mise", `#!/bin/sh
[ "$*" = "-C $PROJECT env --json" ] || exit 1
echo run >> "$MISE_RECORD"
printf '{"PATH":"%s"}' "$PINNED"
`)
	out, err := f.query([]string{"198.51.100.10"}, "status", "host-1", "--project", filepath.Join(f.root, "topology"))
	if err != nil || !strings.Contains(out, "SYSTEM        rescue") {
		t.Fatalf("status: %s, %v", out, err)
	}
	if calls, err := os.ReadFile(os.Getenv("MISE_RECORD")); err != nil || string(calls) != "run\n" {
		t.Fatalf("mise calls: %q, %v", calls, err)
	}
}

func TestRobotReportsMiseFailure(t *testing.T) {
	f := newRobotReads(t)
	stubTool(t, "mise", "#!/bin/sh\necho 'project not trusted' >&2\nexit 1\n")
	_, err := f.query(nil, "list")
	if err == nil || !strings.Contains(err.Error(), "project not trusted") {
		t.Fatalf("want mise failure, got %v", err)
	}
}

func TestRobotReportsWhyCredentialsCannotBeRead(t *testing.T) {
	for _, tc := range []struct{ name, sops, want string }{
		{"locked key", `printf 'fixture-pass \033[31mraw-sentinel' >&2; exit 1`, "cannot read accounts/hetzner-robot.sops.yaml with sops: check that your age key opens it and that it is a mapping of strings"},
		{"no username", `echo '{"username":"","password":"fixture-pass"}'`, "no Robot username or password in accounts/hetzner-robot.sops.yaml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRobotReads(t)
			stubTool(t, "sops", "#!/bin/sh\n"+tc.sops+"\n")
			if _, err := f.query(nil, "list"); err == nil || err.Error() != tc.want {
				t.Fatalf("got %v, want %s", err, tc.want)
			}
		})
	}
}

type robotErrorResponse struct {
	inventory *robotReads
	status    int
	body      string
}

func (r robotErrorResponse) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Path == "/server" {
		return r.inventory.RoundTrip(req)
	}
	if req.URL.Path != "/boot/101/rescue" {
		r.inventory.t.Fatalf("unexpected path %s", req.URL.Path)
	}
	return &http.Response{StatusCode: r.status, Body: io.NopCloser(strings.NewReader(r.body)), Request: req}, nil
}

func TestRobotRescueErrors(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body, want string
	}{
		{"legacy unavailable", 404, `{"error":{"code":"BOOT_NOT_AVAILABLE"}}`, ""},
		{"other missing resource", 404, `{"error":{"code":"SERVER_NOT_FOUND"}}`, "404 Not Found (SERVER_NOT_FOUND)"},
		{"rate limit", 403, `{"error":{"code":"RATE_LIMIT_EXCEEDED","message":"fixture-pass"}}`, "403 Forbidden (RATE_LIMIT_EXCEEDED)"},
		{"unsafe code", 403, `{"error":{"code":"fixture-pass","message":"fixture-user"}}`, "403 Forbidden"},
		{"unknown code", 403, `{"error":{"code":"PRIVATE_VALUE"}}`, "403 Forbidden"},
		{"malformed", 502, "fixture-pass", "502 Bad Gateway"},
		{"wrong status", 401, `{"error":{"code":"BOOT_NOT_AVAILABLE"}}`, "401 Unauthorized (BOOT_NOT_AVAILABLE)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRobotReads(t)
			http.DefaultTransport = robotErrorResponse{f, tc.status, tc.body}
			out, err := f.query(nil, "status", "host-1", "--no-ssh")
			if tc.want == "" {
				if err != nil || !strings.Contains(out, "RESCUE        unknown") {
					t.Fatalf("want unknown, got %s, %v", out, err)
				}
			} else if err == nil || !strings.HasSuffix(err.Error(), tc.want) || out != "" {
				t.Fatalf("want %q, got %s, %v", tc.want, out, err)
			}
		})
	}
}

type robotEdit struct {
	*robotNames
	edit func(string, string) string
}

func (e robotEdit) RoundTrip(req *http.Request) (*http.Response, error) {
	r, err := e.robotNames.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	b, err := io.ReadAll(r.Body)
	r.Body.Close()
	if err != nil {
		return nil, err
	}
	r.Body = io.NopCloser(strings.NewReader(e.edit(req.Method, string(b))))
	return r, nil
}

func TestCancelledRobotHost(t *testing.T) {
	for _, mode := range []string{"manual", "ssh", "denied"} {
		t.Run(mode, func(t *testing.T) {
			f := robotAddProject(t)
			http.DefaultTransport = robotEdit{f, func(_, body string) string { return strings.ReplaceAll(body, `"cancelled":false`, `"cancelled":true`) }}
			args := []string{"host", "add", "atlas", "--hetzner", "--address", "203.0.113.11", "--region", "fsn1.hetzner", "--apply"}
			if mode == "manual" {
				args = append(args, "--cpus", "4", "--memory-mib", "32768")
			} else {
				args = append(args, "--read-hardware")
			}
			if mode == "denied" {
				t.Setenv("HARDWARE_FAILURE", "Permission denied")
			}
			_, err := f.command(noTerminal(), true, args...)
			if (err != nil) != (mode == "denied") {
				t.Fatalf("add: %v", err)
			}
			if mode != "manual" {
				f.checkHardwareSSH()
				b, err := os.ReadFile(f.log)
				if err != nil || strings.Count(string(b), "\n") != 1 {
					t.Fatalf("expected one SSH call: %q %v", b, err)
				}
				for _, opt := range []string{"BatchMode=yes", "UpdateHostKeys=no"} {
					if !strings.Contains(string(b), opt) {
						t.Errorf("missing %s", opt)
					}
				}
				return
			}
			out, err := f.command(noTerminal(), false, "hetzner", "host", "name")
			if err != nil || !strings.Contains(out, "atlas") {
				t.Fatalf("preview %s %v", out, err)
			}
			for i := 0; i < 2; i++ {
				if _, err := f.apply(); err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					f.checkPosts("101=host-1", "202=atlas")
				} else {
					f.checkPosts()
				}
			}
		})
	}
}

func TestRobotLateConflict(t *testing.T) {
	for _, id := range []string{`""`, "", "null", "0", "-1", "false", "202.0", "broken", "[202]", "101", "filename", "same target", `"202"`} {
		t.Run(id, func(t *testing.T) {
			f := newRobotNames(t)
			name, ip := "zeta", "203.0.113.11"
			value := id
			if id == "filename" {
				name = "other"
				value = "202"
			}
			if id == "same target" {
				ip = "198.51.100.10"
				value = "101"
			}
			writeFile(t, "topology/hosts/zeta.yaml", fmt.Sprintf("name: %s\nregion: fsn1.hetzner\naddress: %s\nprovider_id: %s\n"+hostRest, name, ip, value))
			out, err := f.apply()
			if id == `"202"` {
				if err != nil {
					t.Fatal(err)
				}
				f.checkPosts("101=host-1", "202=zeta")
				return
			}
			f.checkPosts()
			if err == nil || !strings.Contains(out+err.Error(), "zeta") {
				t.Fatalf("expected zeta conflict: %s %v", out, err)
			}
		})
	}
}

func TestRobotUnconfirmedRename(t *testing.T) {
	for name, body := range map[string]string{
		"malformed":     "fixture-pass",
		"server_name":   nameServer{101, "198.51.100.10", "wrong"}.response(),
		"server_number": nameServer{202, "198.51.100.10", "host-1"}.response(),
		"server_ip":     nameServer{101, "203.0.113.11", "host-1"}.response(),
	} {
		t.Run(name, func(t *testing.T) {
			f := newRobotNames(t)
			f.host("zeta", "203.0.113.11", 202)
			http.DefaultTransport = robotEdit{f, func(method, b string) string {
				if method == "POST" {
					return body
				}
				return b
			}}
			if _, err := f.apply(); err == nil {
				t.Fatal("unconfirmed rename succeeded")
			}
			f.checkPosts("101=host-1")
			http.DefaultTransport = f
			if _, err := f.apply(); err != nil {
				t.Fatal(err)
			}
			f.checkPosts("202=zeta")
		})
	}
}

func TestRobotAddInvalidServer(t *testing.T) {
	for _, bad := range []string{"duplicate", "dc"} {
		t.Run(bad, func(t *testing.T) {
			f := robotAddProject(t)
			if bad == "duplicate" {
				f.servers[4].id = 202
			} else {
				http.DefaultTransport = robotEdit{f, func(_, s string) string { return strings.ReplaceAll(s, "FSN1-DC18", "-DC18") }}
			}
			_, err := f.command(noTerminal(), false, "host", "add", "atlas", "--hetzner", "--address", "203.0.113.11", "--read-hardware")
			if err == nil {
				t.Fatal("accepted invalid server")
			}
			if b, e := os.ReadFile(f.log); e != nil || len(b) > 0 {
				t.Fatalf("unexpected SSH %q %v", b, e)
			}
		})
	}
}

type redirectRename struct {
	*robotNames
	failure robotFailure
}

func (r *redirectRename) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method == "GET" && req.URL.Path == "/server" {
		return r.robotNames.RoundTrip(req)
	}
	return r.failure.RoundTrip(req)
}

func TestRobotRenameRefusesRedirect(t *testing.T) {
	f := newRobotNames(t)
	f.host("zeta", "203.0.113.11", 202)
	redirect := &redirectRename{f, robotFailure{code: 302}}
	http.DefaultTransport = redirect
	_, err := f.apply()
	if err == nil || redirect.failure.calls != 1 || !strings.Contains(err.Error(), "302") {
		t.Fatalf("redirect calls %d, error %v", redirect.failure.calls, err)
	}
}

func TestRobotMissingNumberAndAddress(t *testing.T) {
	f := newRobotNames(t)
	f.host("zeta", "203.0.113.77", 777)
	out, err := f.apply()
	if err != nil || !strings.Contains(out, "zeta") {
		t.Fatalf("expected skipped zeta: %s %v", out, err)
	}
	f.checkPosts("101=host-1")
}

func TestHetznerHostListAlignment(t *testing.T) {
	f := newRobotNames(t)
	const robot = "production-database-server-with-long-name"
	const host = "database-primary-local-storage"
	const gone = "retired-database-secondary-local-storage"
	f.servers = []nameServer{
		{101, "198.51.100.10", robot},
		{202, "203.0.113.11", "db"},
	}
	f.host(host, "203.0.113.11", 202)
	f.host(gone, "192.0.2.34", 303)
	out, err := f.query([]string{"198.51.100.10", "203.0.113.11"}, "list")
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(out), "\n")
	if len(rows) != 6 {
		t.Fatalf("want header and five hosts, got:\n%s", out)
	}
	for _, tc := range []struct{ row, robot, host, system string }{
		{rows[1], robot, "host-1", "rescue"},
		{rows[2], "db", host, "installed"},
		{rows[5], "-", gone, "-"},
	} {
		for label, value := range map[string]string{"ROBOT-NAME": tc.robot, "HOST-FILE": tc.host, "SYSTEM": tc.system} {
			col := strings.Index(rows[0], label)
			if col < 0 || col >= len(tc.row) || !strings.HasPrefix(tc.row[col:]+" ", value+" ") {
				t.Errorf("want %q under %s:\n%s", value, label, out)
			}
		}
	}
}
