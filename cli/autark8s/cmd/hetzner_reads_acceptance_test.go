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
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const robotInventory = `[
	{"server":{"server_number":101,"server_ip":"198.51.100.10","server_name":"","product":"Server Auction","dc":"FSN1-DC14","status":"ready","cancelled":false,"paid_until":"2026-12-17"}},
	{"server":{"server_number":202,"server_ip":"203.0.113.11","server_name":"","product":"AX102","dc":"FSN1-DC18","status":"ready","cancelled":false}},
	{"server":{"server_number":303,"server_ip":"203.0.113.12","server_name":"","product":"EX44","dc":"NBG1-DC3","status":"ready","cancelled":true}},
	{"server":{"server_number":404,"server_ip":"203.0.113.13","server_name":"","product":"EX44","dc":"NBG1-DC3","status":"ready","cancelled":true}},
	{"server":{"server_number":505,"server_ip":"203.0.113.14","server_name":"","product":"AX52","dc":"FSN1-DC18","status":"ready","cancelled":false}}
]`

type robotReads struct {
	servedAuthError           bool
	t                         *testing.T
	root, log                 string
	unauthorized, unavailable bool
	noServers                 bool
	rescueID                  int
}

func (f *robotReads) RoundTrip(r *http.Request) (*http.Response, error) {
	user, pass, ok := r.BasicAuth()
	if !ok || user != "fixture-user" || pass != "fixture-pass" || r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != "robot-ws.your-server.de" || r.URL.User != nil || r.URL.RawQuery != "" {
		f.t.Error("expected authenticated HTTPS GET to Robot")
		return nil, fmt.Errorf("unexpected Robot request")
	}
	code, body := 200, robotInventory
	switch {
	case r.URL.Path == "/server":
		if f.unauthorized {
			f.servedAuthError = true
			code, body = 401, `{"error":{"status":401,"code":"UNAUTHORIZED","message":"Unauthorized"}}`
		}
		if f.noServers {
			code, body = 404, `{"error":{"status":404,"code":"SERVER_NOT_FOUND","message":"No server found"}}`
		}
	case f.rescueID != 0 && r.URL.Path == fmt.Sprintf("/boot/%d/rescue", f.rescueID):
		body = fmt.Sprintf(`{"rescue":{"server_number":%d,"active":%t,"password":"fixture-rescue-password"}}`, f.rescueID, f.rescueID == 202)
		if f.unavailable {
			code, body = 404, `{"error":{"status":404,"code":"RESCUE_NOT_AVAILABLE","message":"Rescue system not available"}}`
		}
	default:
		f.t.Errorf("unexpected Robot GET %s", r.URL.Path)
		return nil, fmt.Errorf("unexpected Robot endpoint")
	}
	return &http.Response{StatusCode: code, Status: fmt.Sprintf("%d %s", code, http.StatusText(code)), Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func newRobotReads(t *testing.T) *robotReads {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	// macOS's temporary folder is reached through a link, and a shell's $PWD names the folder itself.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	f := &robotReads{t: t, root: root, log: filepath.Join(t.TempDir(), "ssh.log")}
	writeFile(t, f.log, "")
	t.Setenv("SSH_RECORD", f.log)
	t.Setenv("REJECT_HOST_KEY", "no")
	writeFile(t, "accounts/hetzner-robot.sops.yaml", "username: ENC\npassword: ENC\n")
	f.host("host-1", "198.51.100.10", 0)
	f.host("host-2", "198.51.100.11", 0)
	f.host("host-3", "203.0.113.13", 404)
	writeFile(t, "topology/hosts/local.yaml", "name: local\nregion: home.local\naddress: 192.0.2.99\n"+hostRest)
	stubTool(t, "sops", `#!/bin/sh
case "$*" in
 *accounts/hetzner-robot.sops.yaml*) ;;
 *) exit 1 ;;
esac
case "$*" in
 *'"username"'*) printf fixture-user ;;
 *'"password"'*) printf fixture-pass ;;
 *) printf '%s\n' '{"username":"fixture-user","password":"fixture-pass"}' ;;
esac
`)
	stubTool(t, "ssh", `#!/bin/sh
(IFS="$(printf '\t')"; printf '%s\n' "$*") >> "$SSH_RECORD"
if [ "$REJECT_HOST_KEY" = yes ]; then
	printf '%s\n' 'Host key verification failed.' >&2
	exit 255
fi
case "$*" in
 *198.51.100.10\ hostname) echo rescue ;;
 *203.0.113.11\ hostname) echo installed-host ;;
 *) exit 255 ;;
esac
`)
	old := http.DefaultTransport
	http.DefaultTransport = f
	t.Cleanup(func() { http.DefaultTransport = old })
	return f
}

// hostRest is what a host file needs beside its identity.
const hostRest = "libvirt_uri: qemu:///system\nreserve_mib: 1\ncpus: { exclusive: [], shared: [0] }\nhardware: { memory_mib: 1 }\n"

func (f *robotReads) host(name, ip string, id int) {
	body := "name: " + name + "\nregion: fsn1.hetzner\naddress: " + ip + "\n" + hostRest
	if id != 0 {
		body += fmt.Sprintf("provider_id: %d\n", id)
	}
	writeFile(f.t, "topology/hosts/"+name+".yaml", body)
}

func (f *robotReads) query(want []string, args ...string) (string, error) {
	t := f.t
	t.Helper()
	before := projectTree(t, f.root)
	out, err := run(t, append([]string{"hetzner", "host"}, args...)...)
	if !maps.Equal(before, projectTree(t, f.root)) {
		t.Error("project changed")
	}
	raw, e := os.ReadFile(f.log)
	if e != nil {
		t.Fatal(e)
	}
	record := string(raw)
	for _, secret := range []string{"fixture-user", "fixture-pass", "fixture-rescue-password", base64.StdEncoding.EncodeToString([]byte("fixture-user:fixture-pass"))} {
		if strings.Contains(out+fmt.Sprint(err)+record, secret) {
			t.Fatal("credential exposed")
		}
	}
	var probes []string
	for line := range strings.Lines(record) {
		fields := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		if len(fields) < 6 || !slices.Equal(fields[:4], []string{"-o", "ControlMaster=no", "-o", "ControlPath=none"}) || fields[len(fields)-1] != "hostname" {
			t.Fatalf("unexpected SSH probe %q", line)
		}
		checkRobotHostKeyOptions(t, fields[:len(fields)-2])
		probes = append(probes, strings.TrimPrefix(fields[len(fields)-2], "root@"))
	}
	slices.Sort(probes)
	if !slices.Equal(probes, want) {
		t.Errorf("SSH targets %v, want %v", probes, want)
	}
	return out, err
}

func TestHetznerReadsList(t *testing.T) {
	f := newRobotReads(t)
	f.host("host-1", "198.51.100.10", 101)
	out, err := f.query([]string{"198.51.100.10", "203.0.113.11", "203.0.113.14"}, "list")
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(out), "\n")
	if len(rows) != 7 {
		t.Fatalf("want header and six rows, got %s", out)
	}
	header := strings.Fields(rows[0])
	payment := slices.Index(header, "LAST-PAYMENT")
	system := slices.Index(header, "SYSTEM")
	if payment < 0 || system < 0 {
		t.Fatal(rows[0])
	}
	for _, want := range []struct{ ip, state, name, date, system string }{
		{"198.51.100.10", "known", "host-1", "2026-12-17", "rescue"},
		{"203.0.113.11", "new", "", "-", "installed"},
		{"203.0.113.12", "cancelled", "", "-", "-"},
		{"203.0.113.13", "known", "host-3", "-", "-"},
		{"203.0.113.14", "new", "", "-", "unreachable"},
		{"198.51.100.11", "gone", "host-2", "-", "-"},
	} {
		var fields []string
		for _, row := range rows[1:] {
			if parts := strings.Fields(row); slices.Contains(parts, want.ip) {
				fields = parts
			}
		}
		if !slices.Contains(fields, want.state) || (want.name != "" && !slices.Contains(fields, want.name)) {
			t.Errorf("want %v, got %v", want, fields)
			continue
		}
		// Product names can contain spaces before the payment column.
		offset := len(fields) - len(header)
		if payment+offset < 0 || system+offset < 0 || fields[payment+offset] != want.date || fields[system+offset] != want.system {
			t.Errorf("want %v, got %v", want, fields)
		}
	}
}

func TestHetznerReadsListGoesOnPastABrokenHost(t *testing.T) {
	f := newRobotReads(t)
	f.host("host-1", "198.51.100.10", 202)
	writeFile(t, "topology/hosts/host-2.yaml", "name: host-2\n")
	out, err := f.query([]string{"198.51.100.10", "203.0.113.11", "203.0.113.14"}, "list")
	if err != nil {
		t.Fatal(err)
	}
	keyReport(t, out, `(?m)^known +203\.0\.113\.13 .*host-3`, `(?m)^broken +198\.51\.100\.10 .*host-1`, `(?m)^broken +- .*host-2`,
		"host-1: provider_id and Robot address disagree", `topology/hosts/host-2\.yaml:\n  - at '': missing property 'address'`)
}

func TestHetznerReadsWarnOfAFaultTheyDoNotUse(t *testing.T) {
	f := newRobotReads(t)
	writeFile(t, "topology/hosts/host-2.yaml", "name: host-2\nregion: fsn1.hetzner\naddress: 198.51.100.11\n"+strings.Replace(hostRest, "cpus:", "cpu:", 1))
	const warning = "warning: this command does not use what is wrong in topology/hosts/host-2.yaml: run `autark8s check`\n"
	out, err := f.query([]string{"198.51.100.10", "203.0.113.11", "203.0.113.14"}, "list")
	if err != nil || strings.Count(out, "warning:") != 1 || !strings.Contains(out, warning) {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestHetznerReadsNoServers(t *testing.T) {
	f := newRobotReads(t)
	f.noServers = true
	out, err := run(t, "hetzner", "host", "list")
	if err != nil {
		t.Fatal(err)
	}
	keyReport(t, out, `gone +198\.51\.100\.10 .*host-1`)
	if regexp.MustCompile(`(?m)^(new|known|cancelled) `).MatchString(out) {
		t.Errorf("listed a server from an empty account: %s", out)
	}
	_, err = run(t, "hetzner", "host", "status", "host-1")
	if err == nil {
		t.Fatal("found a server in an empty account")
	}
	keyReport(t, err.Error(), "no matching Robot server for host-1")
}

func TestHetznerReadsStatus(t *testing.T) {
	for _, tc := range []struct {
		name           string
		id             int
		rescue, system string
	}{
		{"address", 101, "not armed", "rescue"},
		{"unavailable", 101, "unknown", "rescue"},
		{"no SSH", 101, "not armed", "not checked"},
		{"recorded ID", 202, "armed for the next boot", "not checked"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRobotReads(t)
			f.rescueID = tc.id
			f.unavailable = tc.name == "unavailable"
			if tc.id == 202 {
				f.host("host-1", "203.0.113.11", 202)
			}
			args := []string{"status", "host-1"}
			targets := []string{"198.51.100.10"}
			if tc.system == "not checked" {
				targets = nil
				args = append(args, "--no-ssh")
			}
			out, err := f.query(targets, args...)
			if err != nil {
				t.Fatal(err)
			}
			for label, value := range map[string]string{"HOST": "host-1", "SERVER": fmt.Sprint(tc.id), "STATUS": "ready", "CANCELLED": "false", "RESCUE": tc.rescue, "SYSTEM": tc.system} {
				if !regexp.MustCompile(`(?im)^\s*` + label + `:?[ \t]+` + strings.ReplaceAll(value, " ", `[ \t]+`) + `\b`).MatchString(out) {
					t.Errorf("want %s %s in %s", label, value, out)
				}
			}
		})
	}
}

func TestHetznerReadsRefusal(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		reason string
	}{
		{"missing", []string{"status", "absent"}, `(no host file|not found|no such file|unknown host|does not exist)`},
		{"unmatched", []string{"status", "host-2"}, `(isn't|not found|no matching|not a server|no server|does not match)`},
		{"stale ID", []string{"status", "host-1"}, `(isn't|not found|no matching|not a server|no server|does not match)`},
		{"disagreeing ID", []string{"status", "host-1"}, `provider_id and robot address disagree: 202 at 198\.51\.100\.10`},
		{"authentication list", []string{"list"}, `(401|unauthorized)`},
		{"authentication status", []string{"status", "host-1"}, `(401|unauthorized)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRobotReads(t)
			if tc.name == "stale ID" {
				f.host("host-1", "198.51.100.10", 999)
			}
			if tc.name == "disagreeing ID" {
				f.host("host-1", "198.51.100.10", 202)
			}
			f.unauthorized = strings.HasPrefix(tc.name, "authentication")
			out, err := f.query(nil, tc.args...)
			msg := strings.ToLower(out + fmt.Sprint(err))
			if err == nil || !regexp.MustCompile(tc.reason).MatchString(msg) || strings.Contains(msg, "gone") {
				t.Fatalf("want refusal matching %s, got %s", tc.reason, msg)
			}
			if f.unauthorized && !f.servedAuthError {
				t.Error("expected Robot authentication failure")
			}
			if !f.unauthorized && !strings.Contains(msg, tc.args[1]) {
				t.Errorf("missing host name in %s", msg)
			}
		})
	}
}

func checkRobotHostKeyOptions(t *testing.T, args []string) {
	t.Helper()
	strict := false
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		if strings.HasPrefix(arg, "-F") {
			t.Fatalf("SSH overrides operator configuration with %q", arg)
		}
		if !strings.HasPrefix(arg, "-o") {
			continue
		}
		option := strings.TrimPrefix(arg, "-o")
		if option == "" {
			if len(args) == 0 {
				t.Fatal("missing SSH option")
			}
			option, args = args[0], args[1:]
		}
		parts := strings.FieldsFunc(strings.ToLower(option), func(r rune) bool { return r == '=' || r == ' ' || r == '\t' })
		if len(parts) == 0 {
			t.Fatal("empty SSH option")
		}
		switch parts[0] {
		case "stricthostkeychecking":
			if len(parts) != 2 || parts[1] != "yes" {
				t.Fatalf("unsafe SSH option %q", option)
			}
			strict = true
		case "userknownhostsfile", "globalknownhostsfile", "knownhostscommand", "hostkeyalias":
			t.Fatalf("SSH overrides operator host key lookup with %q", option)
		}
	}
	if !strict {
		t.Fatal("SSH probe lacks StrictHostKeyChecking=yes")
	}
}

func TestHetznerReadsRejectedHostKey(t *testing.T) {
	for _, command := range []string{"list", "status"} {
		t.Run(command, func(t *testing.T) {
			f := newRobotReads(t)
			t.Setenv("REJECT_HOST_KEY", "yes")
			args := []string{command}
			targets := []string{"198.51.100.10"}
			if command == "status" {
				f.rescueID = 101
				args = append(args, "host-1")
			} else {
				targets = append(targets, "203.0.113.11", "203.0.113.14")
			}
			out, err := f.query(targets, args...)
			if err != nil {
				t.Fatal(err)
			}
			if command == "status" {
				if !regexp.MustCompile(`(?im)^[ \t]*system:?[ \t]+unreachable[ \t]*$`).MatchString(out) {
					t.Fatalf("expected unreachable current system, got %s", out)
				}
				return
			}
			rows := strings.Split(strings.TrimSpace(out), "\n")
			header := strings.Fields(rows[0])
			column := slices.Index(header, "SYSTEM")
			if column < 0 {
				t.Fatal(rows[0])
			}
			for _, ip := range targets {
				var states []string
				for _, row := range rows[1:] {
					fields := strings.Fields(row)
					index := len(fields) - len(header) + column
					if slices.Contains(fields, ip) && index >= 0 {
						states = append(states, fields[index])
					}
				}
				if !slices.Equal(states, []string{"unreachable"}) {
					t.Errorf("rejected key for %s gave systems %v", ip, states)
				}
			}
		})
	}
}
