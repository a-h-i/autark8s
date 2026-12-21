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
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0755); err != nil {
			t.Fatal(err)
		}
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
