// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"encoding/base64"
	"fmt"
	"io"
	"maps"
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

type nameServer struct {
	id       int
	ip, name string
}

func (s nameServer) response() string {
	return fmt.Sprintf(`{"server":{"server_number":%d,"server_ip":%q,"server_name":%q,"dc":"FSN1-DC18","product":"AX102","status":"ready","cancelled":false}}`, s.id, s.ip, s.name)
}

type robotNames struct {
	*robotReads
	servers []nameServer
	posts   []string
	failAt  int
	// cancelled is the number of the server Robot lists as cancelled.
	cancelled int
}

func newRobotNames(t *testing.T) *robotNames {
	f := &robotNames{robotReads: newRobotReads(t), servers: []nameServer{
		{101, "198.51.100.10", "old-one"},
		{202, "203.0.113.11", "old-two"},
		{404, "203.0.113.13", "host-3"},
		{505, "192.0.2.99", "local-server"},
		{606, "203.0.113.16", "unrelated"},
	}}
	http.DefaultTransport = f
	return f
}

func (f *robotNames) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == "GET" {
		if _, err := os.Stat("accounts/hetzner-robot.sops.yaml"); os.IsNotExist(err) {
			f.t.Error("Robot lookup without credentials")
		}
		resp, err := f.robotReads.RoundTrip(r)
		if err != nil {
			return nil, err
		}
		resp.Body.Close()
		var rows []string
		for _, s := range f.servers {
			row := s.response()
			if s.id == f.cancelled {
				row = strings.Replace(row, `"cancelled":false`, `"cancelled":true`, 1)
			}
			rows = append(rows, row)
		}
		resp.Body = io.NopCloser(strings.NewReader("[" + strings.Join(rows, ",") + "]"))
		return resp, nil
	}
	user, pass, ok := r.BasicAuth()
	if !ok || user != "fixture-user" || pass != "fixture-pass" || r.Method != "POST" || r.URL.Scheme != "https" || r.URL.Host != "robot-ws.your-server.de" || r.URL.User != nil || r.URL.RawQuery != "" || r.ParseForm() != nil || len(r.PostForm) != 1 || len(r.PostForm["server_name"]) != 1 {
		f.t.Error("expected authenticated Robot server_name form POST")
		return nil, fmt.Errorf("unexpected Robot request")
	}
	for i, s := range f.servers {
		if r.URL.Path != fmt.Sprintf("/server/%d", s.id) {
			continue
		}
		name := r.PostForm.Get("server_name")
		f.posts = append(f.posts, fmt.Sprintf("%d=%s", s.id, name))
		code := 200
		var body string
		if len(f.posts) == f.failAt {
			code = 404
			body = `{"error":{"status":404,"code":"SERVER_NOT_FOUND","message":"Server not found: fixture-pass"}}`
		} else {
			f.servers[i].name = name
			body = f.servers[i].response()
		}
		return &http.Response{StatusCode: code, Status: fmt.Sprintf("%d %s", code, http.StatusText(code)), Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
	f.t.Error("unexpected Robot endpoint")
	return nil, fmt.Errorf("unexpected Robot endpoint")
}

func (f *robotNames) checkPosts(want ...string) {
	f.t.Helper()
	got := slices.Clone(f.posts)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		f.t.Fatalf("POSTs %v, want %v", got, want)
	}
	f.posts = nil
}

func (f *robotNames) command(in io.Reader, allowWrite bool, args ...string) (string, error) {
	t := f.t
	t.Helper()
	before := projectTree(t, f.root)
	out, err := runIn(t, in, args...)
	after := projectTree(t, f.root)
	if (!allowWrite || err != nil) && !maps.Equal(before, after) {
		t.Error("project changed")
	}
	log, e := os.ReadFile(f.log)
	if e != nil {
		t.Fatal(e)
	}
	for _, secret := range []string{"fixture-user", "fixture-pass", base64.StdEncoding.EncodeToString([]byte("fixture-user:fixture-pass"))} {
		if strings.Contains(out+fmt.Sprint(err)+string(log), secret) {
			t.Fatal("credential exposed")
		}
		for _, content := range after {
			if strings.Contains(content, secret) {
				t.Fatal("credential written to project")
			}
		}
	}
	if args[0] == "hetzner" || !slices.Contains(args, "--read-hardware") && args[1] == "add" {
		if len(log) > 0 {
			t.Error("unexpected SSH")
		}
	}
	if args[0] == "host" || !slices.Contains(args, "--apply") {
		f.checkPosts()
	}
	return out, err
}

func robotAddProject(t *testing.T) *robotNames {
	raw, err := os.ReadFile("../../internal/project/testdata/hardware-dedicated.txt")
	if err != nil {
		t.Fatal(err)
	}
	f := newRobotNames(t)
	sops, err := exec.LookPath("sops")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ROBOT_SOPS", sops)
	stubTool(t, "sops", `#!/bin/sh
case "$*" in
	*accounts/hetzner-robot.sops.yaml*) exec "$ROBOT_SOPS" "$@" ;;
esac
`+sopsStub)
	t.Setenv("HARDWARE_FAILURE", "")
	stubTool(t, "ssh", `#!/bin/sh
(IFS="$(printf '\t')"; printf '%s\n' "$*") >> "$SSH_RECORD"
if [ -n "$HARDWARE_FAILURE" ]; then
	echo "$HARDWARE_FAILURE" >&2
	exit 255
fi
cat >/dev/null
cat <<'DATA'
`+string(raw)+"\nDATA\n")
	return f
}

func TestHetznerAdd(t *testing.T) {
	for _, mode := range []string{"hardware", "manual", "ordinary pull"} {
		t.Run(mode, func(t *testing.T) {
			f := robotAddProject(t)
			args := []string{"host", "add", "atlas", "--address", "203.0.113.11"}
			if mode == "ordinary pull" {
				if err := os.Remove("accounts/hetzner-robot.sops.yaml"); err != nil {
					t.Fatal(err)
				}
				args = append(args, "--region", "nbg1.hetzner")
			} else {
				args = append(args, "--hetzner")
			}
			if mode == "hardware" {
				args = append(args, "--read-hardware")
			} else {
				args = append(args, "--cpus", "8", "--memory-mib", "32768")
			}
			if _, err := f.command(noTerminal(), true, args...); err != nil {
				t.Fatal(err)
			}
			want := []string{"provider_id: 202", "region: fsn1.hetzner", "libvirt_uri: qemu+ssh://root@203.0.113.11/system"}
			if mode == "ordinary pull" {
				if _, err := f.command(noTerminal(), true, "host", "pull", "atlas"); err != nil {
					t.Fatal(err)
				}
				want = []string{"region: nbg1.hetzner", "memory_mib: 64081"}
			} else if mode == "manual" {
				want = append(want, "shared: [0, 1, 2, 3, 4, 5, 6, 7]", "memory_mib: 32768")
			} else {
				want = append(want, "memory_mib: 64081", "nvme-EXAMPLE_NVME_512GB_S0000001")
				f.checkHardwareSSH()
			}
			files := projectTree(t, f.root)
			host := files[filepath.Join(f.root, "topology/hosts/atlas.yaml")]
			for _, s := range want {
				if !strings.Contains(host, s) {
					t.Errorf("missing %q in %s", s, host)
				}
			}
			if mode == "ordinary pull" && strings.Contains(host, "provider_id:") {
				t.Error("pull added provider ID")
			}
			if !strings.Contains(files[filepath.Join(f.root, "ansible/inventory/host_vars/atlas.sops.yaml")], "luks_passphrase: ENC[stub]") {
				t.Error("missing encrypted passphrase")
			}
		})
	}
}

func (f *robotNames) checkHardwareSSH() {
	t := f.t
	t.Helper()
	raw, err := os.ReadFile(f.log)
	if err != nil || len(raw) == 0 {
		t.Fatal("missing SSH record")
	}
	for line := range strings.Lines(string(raw)) {
		args := strings.Split(strings.TrimSpace(line), "\t")
		checkRobotHostKeyOptions(t, args)
		if !slices.Contains(args, "203.0.113.11") && !slices.Contains(args, "root@203.0.113.11") {
			t.Fatal("wrong SSH target")
		}
		opts := strings.ToLower(strings.ReplaceAll(line, "-o", ""))
		if !strings.Contains(opts, "controlmaster=no") || !strings.Contains(opts, "controlpath=none") || slices.Contains(args, "-M") || slices.Contains(args, "-S") {
			t.Fatal("SSH connection sharing possible")
		}
	}
}

func TestHetznerAddRefusal(t *testing.T) {
	for _, tc := range []struct{ kind, reason string }{
		{"name", "exists|already|duplicate"},
		{"address", "address|198.51.100.10"},
		{"id", "provider|202|server number"},
		{"missing", "no .*server|not found|no match|not a server|does not match"},
		{"ambiguous", "multiple|ambiguous|more than one|duplicate|two servers"},
		{"region", "region|nbg1"},
		{"unknown key", "host key|ssh"},
		{"changed key", "identification|host key|ssh"},
		{"failed read", "hardware|ssh|permission denied"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			f := robotAddProject(t)
			name, ip := "atlas", "203.0.113.11"
			var extra []string
			failure := ""
			switch tc.kind {
			case "name":
				name = "host-1"
			case "address":
				ip = "198.51.100.10"
			case "id":
				f.host("host-1", "198.51.100.10", 202)
			case "missing":
				ip = "192.0.2.77"
			case "ambiguous":
				f.servers[4].ip = ip
			case "region":
				extra = []string{"--region", "nbg1.hetzner"}
			case "unknown key":
				failure = "Host key verification failed."
			case "changed key":
				failure = "REMOTE HOST IDENTIFICATION HAS CHANGED!"
			case "failed read":
				failure = "Permission denied (publickey)."
			}
			t.Setenv("HARDWARE_FAILURE", failure)
			home := os.Getenv("HOME")
			before := projectTree(t, home)
			args := []string{"host", "add", name, "--address", ip, "--hetzner", "--read-hardware"}
			out, err := f.command(noTerminal(), false, append(args, extra...)...)
			if !maps.Equal(before, projectTree(t, home)) {
				t.Error("operator files changed")
			}
			if failure != "" {
				f.checkHardwareSSH()
			} else if raw, e := os.ReadFile(f.log); e != nil || len(raw) > 0 {
				t.Error("expected refusal before SSH")
			}
			if err == nil || !regexp.MustCompile("(?i)"+tc.reason).MatchString(out+fmt.Sprint(err)) {
				t.Fatalf("expected %s refusal, got %s %v", tc.kind, out, err)
			}
		})
	}
}

type rejectPrompt struct{ t *testing.T }

func (p rejectPrompt) Read([]byte) (int, error) { p.t.Error("preview prompted"); return 0, io.EOF }

func (f *robotNames) apply() (string, error) {
	return f.command(noTerminal(), false, "hetzner", "host", "name", "--apply")
}

func TestHetznerNamePreviewAndApply(t *testing.T) {
	f := newRobotNames(t)
	f.host("atlas", "203.0.113.11", 202)
	out, err := f.command(interact.AsTerminal(rejectPrompt{t}), false, "hetzner", "host", "name")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"101", "198.51.100.10", "old-one", "host-1", "202", "203.0.113.11", "old-two", "atlas", "host-2"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
	if !regexp.MustCompile("(?i)missing|gone|skip|not found|no match|no server|unmatched").MatchString(out) {
		t.Errorf("missing server not reported in %s", out)
	}
	if _, err := f.apply(); err != nil {
		t.Fatal(err)
	}
	f.checkPosts("101=host-1", "202=atlas")
	if _, err := f.apply(); err != nil {
		t.Fatal(err)
	}
	f.checkPosts()
}

func TestHetznerNameConflict(t *testing.T) {
	for _, kind := range []string{"ID and IP disagree", "stale ID with matching IP", "ambiguous IP"} {
		t.Run(kind, func(t *testing.T) {
			f := newRobotNames(t)
			switch kind {
			case "ID and IP disagree":
				f.host("zeta", "203.0.113.16", 202)
			case "stale ID with matching IP":
				f.host("zeta", "203.0.113.11", 909)
			case "ambiguous IP":
				f.host("zeta", "203.0.113.11", 0)
				f.servers[4].ip = "203.0.113.11"
			}
			out, err := f.apply()
			f.checkPosts()
			msg := out + fmt.Sprint(err)
			if err == nil || !strings.Contains(msg, "zeta") || !regexp.MustCompile("(?i)conflict|disagree|mismatch|does not match|different|ambiguous|multiple|more than one|duplicate|stale|points to|belongs to").MatchString(msg) {
				t.Fatalf("expected target conflict, got %s", msg)
			}
		})
	}
}

func TestHetznerNameRetry(t *testing.T) {
	f := newRobotNames(t)
	f.host("atlas", "203.0.113.11", 202)
	f.host("zephyr", "203.0.113.16", 606)
	f.failAt = 2
	out, err := f.apply()
	if err == nil || len(f.posts) != 2 {
		t.Fatalf("expected stop at second POST, got %v, %s %v", f.posts, out, err)
	}
	msg := out + "\n" + fmt.Sprint(err)
	remaining := []string{"101=host-1", "202=atlas", "606=zephyr"}
	for i, post := range f.posts {
		id, name, _ := strings.Cut(post, "=")
		status := "renamed|completed|updated|success|done|changed|applied"
		if i == 1 {
			status = "failed|error|404|not found|SERVER_NOT_FOUND"
		}
		target := "(" + id + "|" + name + ")"
		report := regexp.MustCompile("(?i)(" + status + ").*" + target + "|" + target + ".*(" + status + ")")
		if !slices.Contains(remaining, post) || !report.MatchString(msg) {
			t.Fatalf("expected report for %s in %s", post, msg)
		}
		if i == 0 {
			remaining = slices.DeleteFunc(remaining, func(s string) bool { return s == post })
		}
	}
	f.posts = nil
	f.failAt = 0
	if _, err := f.apply(); err != nil {
		t.Fatal(err)
	}
	f.checkPosts(remaining...)
}
