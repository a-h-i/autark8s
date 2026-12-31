// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"encoding/base64"
	"fmt"
	"io"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"go.yaml.in/yaml/v4"
)

const switchFile = "topology/vswitches/blue.yaml"
const boundBlue = "name: blue\nprovider_id: 42\nvlan: 4012\n"
const statusBlue = "hetzner vswitch status blue"
const emptyBlue = boundBlue + "clusters: {}\n"
const ciBlue = boundBlue + "clusters: {ci: {addresses: []}}\n"

type switchRobot struct {
	*robotNames
	replies                robotReplies
	catalog, detail, fault string
	writes                 []string
	reads                  int
	afterWrite             func()
	confirmationReads      []string
}

func newSwitchRobot(t *testing.T) *switchRobot {
	f := &switchRobot{robotNames: newRobotNames(t), replies: pickRobotReplies(t)}
	t.Setenv("AUTARK8S_PROJECT", f.root)
	http.DefaultTransport = f
	for i, s := range f.servers[:3] {
		f.host(fmt.Sprintf("host-%d", i+1), s.ip, s.id)
	}
	writeFile(t, "topology/clusters/ci.yaml", "name: ci\nid: 1\nhosts: [host-1, host-2]\n")
	writeFile(t, "topology/clusters/prod.yaml", "name: prod\nid: 2\nhosts: [host-2, host-3]\n")
	f.network(42, 4012, "", "")
	return f
}

func switchSummary(id, vlan int, cancelled bool) string {
	return fmt.Sprintf(`{"id":%d,"vlan":%d,"name":"blue","cancelled":%t}`, id, vlan, cancelled)
}

func (f *switchRobot) network(id, vlan int, members, subnets string) {
	s := switchSummary(id, vlan, false)
	f.catalog = "[" + s + "]"
	f.detail = strings.TrimSuffix(s, "}") + `,"cloud_network":[],"server":[` + members + `],"subnet":[` + subnets + `]}`
}

func (f *switchRobot) members(indices ...int) string {
	var rows []string
	for _, i := range indices {
		s := f.servers[i]
		rows = append(rows, fmt.Sprintf(`{"server_ip":%q,"server_number":%d,"server_ipv6_net":"2001:db8::","status":"ready"}`, s.ip, s.id))
	}
	return strings.Join(rows, ",")
}

func (f *switchRobot) RoundTrip(r *http.Request) (*http.Response, error) {
	reply := func(code int, body string) (*http.Response, error) {
		return &http.Response{StatusCode: code, Status: fmt.Sprintf("%d %s", code, http.StatusText(code)), Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
	user, pass, ok := r.BasicAuth()
	if !ok || user != "fixture-user" || pass != "fixture-pass" || r.URL.Scheme != "https" || r.URL.Host != "robot-ws.your-server.de" || r.URL.User != nil || r.URL.RawQuery != "" {
		f.t.Fatal("expected authenticated HTTPS Robot request")
	}
	path := r.URL.Path
	if r.Method == "GET" {
		f.reads++
		if len(f.writes) > 0 && strings.HasPrefix(f.writes[len(f.writes)-1], "member") {
			f.t.Fatal("polled after queuing membership")
		}
		if len(f.writes) > 0 && strings.HasPrefix(f.writes[0], "cancel ") {
			f.confirmationReads = append(f.confirmationReads, path)
			if path == "/vswitch/43" {
				f.t.Fatal("followed a replacement ID")
			}
			if path == "/vswitch" && f.fault == "list failed" || path == "/vswitch/42" && f.fault == "detail failed" {
				return reply(503, `{"error":{"code":"UNAVAILABLE","status":503,"message":"raw-sentinel"}}`)
			}
			if path == "/vswitch/42" && f.fault == "wrong 404" {
				return reply(404, `{"error":{"code":"SERVER_NOT_FOUND","status":404,"message":"raw-sentinel"}}`)
			}
		}
		if f.fault == "denied" {
			return reply(401, `{"error":{"code":"UNAUTHORIZED","status":401,"message":"raw-sentinel"}}`)
		}
		switch path {
		case "/server":
			return f.robotNames.RoundTrip(r)
		case "/vswitch":
			return reply(200, f.catalog)
		case "/vswitch/42", "/vswitch/43":
			if f.detail == "" {
				return reply(404, `{"error":{"code":"NOT_FOUND","status":404,"message":"Not found"}}`)
			}
			return reply(200, f.detail)
		}
	}
	if r.Method == http.MethodPost || r.Method == http.MethodDelete {
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/x-www-form-urlencoded" {
			f.t.Fatalf("%s %s requires a form Content-Type", r.Method, path)
		}
	}
	if r.Body == nil {
		f.t.Fatalf("unexpected %s %s", r.Method, path)
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		f.t.Fatal(err)
	}
	form, err := url.ParseQuery(string(raw))
	if err != nil {
		f.t.Fatal(err)
	}
	switch r.Method + " " + path {
	case "POST /vswitch":
		f.writes = append(f.writes, "create "+form.Encode())
	case "DELETE /vswitch/42":
		f.writes = append(f.writes, "cancel "+form.Encode())
	case "POST /vswitch/42/server", "DELETE /vswitch/42/server":
		ids := form["server[]"]
		if len(form) != 1 || len(ids) == 0 {
			f.t.Fatal("expected server[] numbers")
		}
		slices.Sort(ids)
		f.writes = append(f.writes, "member "+r.Method+" "+strings.Join(ids, ","))
	default:
		f.t.Fatalf("unexpected %s %s", r.Method, path)
	}
	if f.afterWrite != nil {
		f.afterWrite()
	}
	if f.fault == "lost" {
		return nil, io.ErrUnexpectedEOF
	}
	if f.fault == "already cancelled" {
		if f.replies == observedReplies {
			return reply(404, `{"error":{"status":404,"code":"NOT_FOUND","message":"raw-sentinel"}}`)
		}
		return reply(409, `{"error":{"status":409,"code":"CONFLICT","message":"raw-sentinel"}}`)
	}
	repeatedAdd := f.replies == observedReplies && r.Method+" "+path == "POST /vswitch/42/server"
	if f.fault == "busy" && !repeatedAdd {
		return reply(409, `{"error":{"status":409,"code":"VSWITCH_IN_PROCESS","message":"raw-sentinel"}}`)
	}
	if path == "/vswitch" {
		if f.replies == observedReplies {
			return reply(http.StatusOK, f.detail)
		}
		return reply(http.StatusCreated, f.detail)
	}
	if r.Method == http.MethodPost {
		return reply(http.StatusCreated, "")
	}
	return reply(200, "")
}

func (f *switchRobot) invoke(success, change bool, want []string, command string) string {
	t := f.t
	t.Helper()
	before := projectTree(t, f.root)
	f.writes = nil
	f.confirmationReads = nil
	f.reads = 0
	args := strings.Fields(command)
	out, err := runIn(t, interact.AsTerminal(rejectPrompt{t}), args...)
	if err != nil {
		out += "\n" + err.Error()
	}
	if strings.Contains(out, base64.StdEncoding.EncodeToString([]byte("fixture-user:fixture-pass"))) || strings.Contains(out, "raw-sentinel") || strings.Contains(out, "fixture-pass") || strings.Contains(out, "fixture-user") {
		t.Fatal("provider data leaked")
	}
	if strings.Contains(out, "autark8s hetzner [command]") || strings.Contains(out, "unknown command") || strings.Contains(out, "unknown flag") {
		t.Fatalf("missing CLI interface: %s", out)
	}
	if (err == nil) != success {
		t.Fatalf("%s success=%t, want %t: %s", command, err == nil, success, out)
	}
	after := projectTree(t, f.root)
	if change {
		for _, tree := range []map[string]string{before, after} {
			delete(tree, filepath.Join(f.root, switchFile))
			delete(tree, filepath.Join(f.root, filepath.Dir(switchFile)))
		}
	}
	if !maps.Equal(before, after) {
		t.Error("unexpected project change")
	}
	if !slices.Equal(f.writes, want) {
		t.Fatalf("writes %v, want %v", f.writes, want)
	}
	return out
}

func blueContent(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(switchFile)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func checkBlue(t *testing.T, want string) {
	t.Helper()
	var gotDoc, wantDoc map[string]any
	if err := yaml.Unmarshal([]byte(blueContent(t)), &gotDoc); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal([]byte(want), &wantDoc); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotDoc, wantDoc) {
		t.Errorf("got %v, want %v", gotDoc, wantDoc)
	}
}

const syncBlue = "hetzner vswitch sync blue"
const applyBlue = syncBlue + " --apply"
const deleteBlue = "hetzner vswitch delete blue"
const cancelBlue = deleteBlue + " --apply"
const importBlue = "vswitch add blue --hetzner"

func TestHetznerVSwitchOffline(t *testing.T) {
	f := newSwitchRobot(t)
	if err := os.Remove("accounts/hetzner-robot.sops.yaml"); err != nil {
		t.Fatal(err)
	}
	f.invoke(true, true, nil, "vswitch add blue --cluster ci")
	keyReport(t, blueContent(t), "ci:", `vlan: 40[0-9]{2}`)
	if f.reads != 0 {
		t.Fatal("offline allocation contacted Robot")
	}
}

func TestHetznerVSwitchInspect(t *testing.T) {
	f := newSwitchRobot(t)
	f.network(42, 4012, f.members(0), switchSubnet(0))
	f.catalog = "[" + switchSummary(41, 4011, true) + "," + switchSummary(42, 4012, false) + "]"
	keyReport(t, f.invoke(true, false, nil, "hetzner vswitch list"), "41", "42", "4011", "4012", "blue", "cancel")
	keyReport(t, f.invoke(true, false, nil, "hetzner vswitch status blue"), "42", "4012", "ready", "101|198.51.100.10", "192.0.2.0")
	f.invoke(true, true, nil, importBlue+" --cluster ci")
	checkBlue(t, ciBlue+"subnets: ["+switchSubnet(0)+"]\n")
	keyReport(t, f.invoke(false, false, nil, importBlue), "exist|overwrite")
}

func TestHetznerVSwitchImportEmpty(t *testing.T) {
	f := newSwitchRobot(t)
	f.network(42, 4012, f.members(0, 4), "")
	f.invoke(true, true, nil, importBlue)
	keyReport(t, blueContent(t), `clusters:\s*\{\}`, "provider_id: 42", "vlan: 4012")
	for _, apply := range []bool{false, true} {
		cmd := syncBlue
		var writes []string
		if apply {
			cmd = applyBlue
			writes = []string{"member DELETE 101,606"}
		}
		keyReport(t, f.invoke(true, false, writes, cmd), "all", "remov|detach|disconnect", "101|198.51.100.10", "606|203.0.113.16")
	}
}

func switchSubnet(base int) string {
	return fmt.Sprintf(`{"ip":"192.0.2.%d","mask":29,"gateway":"192.0.2.%d"}`, base, base+1)
}

func TestHetznerVSwitchRefusal(t *testing.T) {
	active := switchSummary(42, 4012, false)
	for _, tc := range []struct{ name, cmd, local, catalog, reason string }{
		{"explicit VLAN", importBlue + " --vlan 4012", "", "", "vlan"},
		{"not found", importBlue, "", "[]", "not found|no .*match|no .*active|missing"},
		{"cancelled", importBlue, "", "[" + switchSummary(42, 4012, true) + "]", "cancel|active|not found"},
		{"ambiguous", importBlue, "", "[" + active + "," + switchSummary(43, 4013, false) + "]", "multiple|ambiguous|more than one|duplicate"},
		{"bad cluster", importBlue + " --cluster absent", "", "", "absent"},
		{"missing local", applyBlue, "", "", "missing|not found|no such|declare"},
		{"no VLAN", applyBlue, "name: blue\nclusters: {}\n", "[]", "vlan"},
		{"no adoption", applyBlue, "name: blue\nvlan: 4012\nclusters: {}\n", "", "exist|bind|provider_id|import"},
		{"VLAN of another name", applyBlue, "name: blue\nvlan: 4012\nclusters: {}\n", "[" + strings.ReplaceAll(active, "blue", "other") + "]", "Robot ID 42 already exists with this name or VLAN"},
		{"status of a bad ID", statusBlue, "name: blue\nprovider_id: bad\nclusters: {}\n", "", "at '/provider_id': expected integer"},
		{"status of a file with another name", statusBlue, "name: red\nclusters: {}\n", "", "name is red, but the file is blue.yaml"},
		{"malformed inventory", applyBlue, "name: blue\nvlan: 4012\nclusters: {}\n", "[{", "invalid Robot response for /vswitch"},
		{"incomplete inventory", applyBlue, "name: blue\nvlan: 4012\nclusters: {}\n", "[{}]", "invalid or duplicate Robot vSwitch identity"},
		{"unbound delete", cancelBlue, "name: blue\nvlan: 4012\nclusters: {}\n", "", "bound|provider_id|binding"},
		{"in use", cancelBlue, ciBlue, "", "cluster|ci"},
		{"missing clusters", applyBlue, boundBlue, "", "missing property 'clusters'"},
		{"null clusters", applyBlue, boundBlue + "clusters: null\n", "", "nulls, aliases and merges are unsafe"},
		{"wrong clusters", applyBlue, boundBlue + "clusters: [ci]\n", "", "/clusters': expected object"},
		{"unknown cluster", applyBlue, boundBlue + "clusters: {absent: {addresses: []}}\n", "", "absent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSwitchRobot(t)
			f.network(42, 4012, f.members(4), "")
			if tc.local != "" {
				writeFile(t, switchFile, tc.local)
			}
			if tc.catalog != "" {
				f.catalog = tc.catalog
			}
			keyReport(t, f.invoke(false, false, nil, tc.cmd), tc.reason)
		})
	}
}

func TestHetznerVSwitchBinding(t *testing.T) {
	for _, cmd := range []string{applyBlue, cancelBlue} {
		for _, state := range []string{"gone", "replaced", "renamed", "cancelled"} {
			t.Run(cmd+"/"+state, func(t *testing.T) {
				f := newSwitchRobot(t)
				writeFile(t, switchFile, emptyBlue)
				switch state {
				case "gone":
					f.catalog = "[]"
					f.detail = ""
				case "replaced":
					f.catalog = "[" + switchSummary(43, 4012, false) + "]"
					f.detail = ""
				case "renamed":
					f.catalog = strings.ReplaceAll(f.catalog, "blue", "other")
					f.detail = strings.ReplaceAll(f.detail, "blue", "other")
				case "cancelled":
					f.catalog = strings.ReplaceAll(f.catalog, "false", "true")
					f.detail = strings.ReplaceAll(f.detail, "false", "true")
				}
				keyReport(t, f.invoke(false, false, nil, cmd), "42|provider_id", "missing|not found|cancel|mismatch|different|rename|stale|does not match|no longer")
			})
		}
	}
}

func TestHetznerVSwitchTopology(t *testing.T) {
	for _, state := range []string{"missing host", "empty hosts", "malformed hosts", "missing ID", "missing IPv4", "stale ID", "conflicting IP", "duplicate server", "unknown server", "cancelled server", "shared server", "denied", "missing credentials", "incomplete members"} {
		t.Run(state, func(t *testing.T) {
			f := newSwitchRobot(t)
			f.network(42, 4013, f.members(4), "")
			writeFile(t, switchFile, ciBlue)
			reason := "host-2|202|203.0.113.11"
			switch state {
			case "missing host":
				if err := os.Remove("topology/hosts/host-2.yaml"); err != nil {
					t.Fatal(err)
				}
			case "empty hosts", "malformed hosts":
				hosts := "[]"
				if state == "malformed hosts" {
					hosts = "host-1"
				}
				writeFile(t, "topology/clusters/ci.yaml", "name: ci\nid: 1\nhosts: "+hosts+"\n")
				reason = "host|ci"
			case "missing ID":
				f.host("host-2", "203.0.113.11", 0)
			case "missing IPv4":
				f.host("host-2", "", 202)
			case "stale ID":
				f.host("host-2", "203.0.113.11", 999)
			case "conflicting IP":
				f.host("host-2", "198.51.100.10", 202)
			case "duplicate server":
				f.servers = append(f.servers, f.servers[1])
				reason = "duplicate|ambiguous|202|203.0.113.11"
			case "unknown server":
				f.host("host-2", "192.0.2.77", 999)
				reason = `host-2: no active Robot server 999 at 192\.0\.2\.77`
			case "cancelled server":
				f.cancelled = 202
				reason = `host-2: no active Robot server 202 at 203\.0\.113\.11`
			case "shared server":
				f.host("host-2", "198.51.100.10", 101)
				reason = "multiple project hosts claim Robot server 101: host-1 and host-2"
			case "denied":
				f.fault = "denied"
				reason = "401|unauthorized|denied"
			case "missing credentials":
				if err := os.Remove("accounts/hetzner-robot.sops.yaml"); err != nil {
					t.Fatal(err)
				}
				reason = "account|credential|sops"
			case "incomplete members":
				f.detail = switchSummary(42, 4013, false)
				reason = "missing|incomplete|server|subnet"
			}
			keyReport(t, f.invoke(false, false, nil, applyBlue), reason)
		})
	}
}

const addBatch = "member POST 101,404"
const removeBatch = "member DELETE 505,606"
const sharedBlue = boundBlue + "clusters:\n  ci: {addresses: []}\n  prod: {addresses: []}\n"

var batchLabels = map[string]*regexp.Regexp{
	"queued":      regexp.MustCompile(`(?i)\bqueued\b`),
	"refused":     regexp.MustCompile(`(?i)\b(busy|refus\w*|reject\w*|409|VSWITCH_IN_PROCESS)\b`),
	"uncertain":   regexp.MustCompile(`(?i)\b(uncertain|unknown|unconfirmed|not confirmed)\b`),
	"unattempted": regexp.MustCompile(`(?i)\b(skip\w*|not attempted|unattempted|not sent|not tried)\b`),
}

func batchOutcome(line string) string {
	outcome := ""
	for label, pattern := range batchLabels {
		if pattern.MatchString(line) {
			if outcome != "" {
				return "ambiguous"
			}
			outcome = label
		}
	}
	return outcome
}

func batchReport(t *testing.T, out, result string, servers ...string) {
	t.Helper()
	for _, server := range servers {
		id := regexp.MustCompile(server)
		found := false
		heading := ""
		indent := 0
		for _, line := range strings.Split(strings.ReplaceAll(out, ";", "\n"), "\n") {
			text := strings.TrimLeft(line, " \t")
			depth := len(line) - len(text)
			if depth <= indent {
				heading = ""
			}
			outcome := batchOutcome(text)
			if outcome == "" {
				outcome = heading
			} else {
				heading, indent = outcome, depth
			}
			if outcome == "" || !id.MatchString(text) {
				continue
			}
			if outcome != result {
				t.Errorf("server %s reported as %s, want %s in %s", server, outcome, result, out)
			}
			found = true
		}
		if !found {
			t.Errorf("missing %s outcome for server %s in %s", result, server, out)
		}
	}
}

func checkPendingDirection(t *testing.T, out string) {
	t.Helper()
	direction := regexp.MustCompile(`(?i)\b(adding|removing|attaching|detaching|pending addition|pending removal)\b`)
	neutral := regexp.MustCompile(`(?i)\b(adding or removing|removing or adding|attaching or detaching|detaching or attaching)\b`)
	pendingID := regexp.MustCompile(strings.Join(slices.Concat(addedServers, removedServers), "|"))
	for _, line := range strings.Split(out, "\n") {
		if pendingID.MatchString(line) && direction.MatchString(neutral.ReplaceAllString(line, "")) {
			t.Errorf("inferred a direction for pending membership in %s", line)
		}
	}
}

func TestHetznerVSwitchQueue(t *testing.T) {
	f := newSwitchRobot(t)
	writeFile(t, switchFile, sharedBlue)
	f.network(42, 4012, f.members(1, 3, 4), "")
	for _, cmd := range []string{syncBlue, applyBlue} {
		var want []string
		if cmd == applyBlue {
			want = []string{addBatch, removeBatch}
		}
		out := f.invoke(true, false, want, cmd)
		keyReport(t, out, "add|attach", "remov|detach", "101|198.51.100.10", "404|203.0.113.13", "505|192.0.2.99", "606|203.0.113.16")
		if cmd == applyBlue {
			keyReport(t, out, "autark8s hetzner vswitch status blue")
			batchReport(t, out, "queued", addedServers...)
			batchReport(t, out, "queued", removedServers...)
		}
	}
	f.network(42, 4012, f.members(1)+","+strings.ReplaceAll(f.members(0, 2, 3, 4), "ready", "in process"), "")
	keyReport(t, f.invoke(true, false, nil, "hetzner vswitch status blue"), "pending|in process|queued", "101|198.51.100.10", "606|203.0.113.16")
	pending := f.invoke(true, false, nil, applyBlue)
	keyReport(t, pending, "pending|in process|queued", "autark8s hetzner vswitch status blue")
	checkPendingDirection(t, pending)
	f.network(42, 4012, f.members(0, 1, 2), "")
	keyReport(t, f.invoke(true, false, nil, applyBlue), "no change|nothing|up.to.date|in sync|already")
}

var addedServers = []string{`\b101\b|198\.51\.100\.10\b`, `\b404\b|203\.0\.113\.13\b`}
var removedServers = []string{`\b505\b|192\.0\.2\.99\b`, `\b606\b|203\.0\.113\.16\b`}

func TestHetznerVSwitchPartial(t *testing.T) {
	for _, fault := range []string{"busy", "lost"} {
		t.Run(fault, func(t *testing.T) {
			f := newSwitchRobot(t)
			writeFile(t, switchFile, sharedBlue)
			f.network(42, 4013, f.members(1, 3, 4), "")
			f.afterWrite = func() {
				if !strings.Contains(blueContent(t), "vlan: 4013") {
					t.Error("membership changed before local refresh")
				}
				if len(f.writes) == 2 {
					f.fault = fault
				}
			}
			out := f.invoke(false, true, []string{addBatch, removeBatch}, applyBlue)
			keyReport(t, blueContent(t), "vlan: 4013", "provider_id: 42", "ci:")
			batchReport(t, out, "queued", addedServers...)
			if fault == "busy" {
				batchReport(t, out, "refused", removedServers...)
				keyReport(t, out, "busy|in.process|409", "status", "ready", "rerun|run again|retry|re-run")
			} else {
				batchReport(t, out, "uncertain", removedServers...)
			}
			f.fault = ""
			f.afterWrite = nil
			f.network(42, 4013, f.members(1, 3, 4)+","+strings.ReplaceAll(f.members(0, 2), "ready", "in process"), "")
			keyReport(t, f.invoke(false, false, nil, applyBlue), "pending|in process|busy", "505|192.0.2.99", "606|203.0.113.16", "status")
			f.network(42, 4013, f.members(0, 1, 2, 3, 4), "")
			f.invoke(true, false, []string{removeBatch}, applyBlue)
		})
	}
}

func TestHetznerVSwitchRefresh(t *testing.T) {
	for _, mode := range []string{"append", "renumber", "stranded", "collision"} {
		t.Run(mode, func(t *testing.T) {
			f := newSwitchRobot(t)
			a, b, c, d := switchSubnet(0), switchSubnet(8), switchSubnet(16), switchSubnet(24)
			local, remote, want := a+","+b, c+","+a+","+b, a+","+b+","+c
			if mode == "renumber" {
				local = a + "," + b + "," + c + "," + d
				remote = d + "," + c + "," + a
				want = a + "," + c + "," + d
			}
			if mode == "stranded" {
				remote = b
			}
			if mode == "collision" {
				writeFile(t, "topology/vswitches/red.yaml", "name: red\nvlan: 4013\nclusters: {}\n")
			}
			suffix := "\n# keep this note\nclusters:\n  ci:\n    addresses: [{ip: 192.0.2.2, prefix: 32}] # reserved\n"
			writeFile(t, switchFile, boundBlue+"subnets: ["+local+"]"+suffix)
			f.network(42, 4013, f.members(0, 1), remote)
			for _, cmd := range []string{syncBlue, applyBlue} {
				if mode == "stranded" || mode == "collision" {
					reason := "192.0.2.2|address"
					if mode == "collision" {
						reason = "4013|red"
					}
					out := f.invoke(false, false, nil, cmd)
					keyReport(t, out, reason)
					if mode == "stranded" {
						keyReport(t, out, "checked against the subnets Robot gave")
					}
					continue
				}
				out := f.invoke(true, cmd == applyBlue, nil, cmd)
				keyReport(t, out, "4013")
				if mode == "renumber" {
					keyReport(t, out, `192\.0\.2\.16/29.*212.*211`, `192\.0\.2\.24/29.*213.*212`, "re.?apply", "node")
				}
			}
			if mode == "append" || mode == "renumber" {
				checkBlue(t, strings.Replace(boundBlue, "4012", "4013", 1)+"subnets: ["+want+"]"+suffix)
				keyReport(t, blueContent(t), "# keep this note", "# reserved")
			}
		})
	}
}

func TestHetznerVSwitchCreate(t *testing.T) {
	eachRobotReplies(t, testVSwitchCreate)
}

func testVSwitchCreate(t *testing.T, _ robotReplies) {
	for _, mode := range []string{"empty", "members", "lost", "unconfirmed"} {
		t.Run(mode, func(t *testing.T) {
			f := newSwitchRobot(t)
			clusters := "clusters: {}\n"
			if mode == "members" {
				clusters = "clusters: {ci: {addresses: []}}\n"
			}
			writeFile(t, switchFile, "name: blue\nvlan: 4012\n"+clusters)
			f.catalog = "[]"
			keyReport(t, f.invoke(true, false, nil, syncBlue), "creat", "blue", "4012")
			want := []string{"create name=blue&vlan=4012"}
			switch mode {
			case "lost", "unconfirmed":
				if mode == "lost" {
					f.fault = "lost"
				} else {
					f.detail = "{}"
				}
				keyReport(t, f.invoke(false, false, want, applyBlue), "uncertain|unknown|confirm|verify|check|invalid|missing")
				f.fault = ""
				f.network(42, 4012, "", "")
				keyReport(t, f.invoke(false, false, nil, applyBlue), "exist|bind|provider_id|import")
				return
			case "members":
				want = append(want, "member POST 101,202")
				f.afterWrite = func() {
					if len(f.writes) > 1 {
						keyReport(t, blueContent(t), "provider_id: 42")
					}
				}
			}
			f.invoke(true, true, want, applyBlue)
			keyReport(t, blueContent(t), "provider_id: 42", "vlan: 4012")
			members := ""
			if mode == "members" {
				members = f.members(0, 1)
			}
			f.network(42, 4012, members, "")
			f.invoke(true, false, nil, applyBlue)
		})
	}
}

func TestHetznerVSwitchCancel(t *testing.T) {
	for _, mode := range []string{"success", "lost", "edited"} {
		t.Run(mode, func(t *testing.T) {
			f := newSwitchRobot(t)
			f.network(42, 4012, f.members(0, 4), switchSubnet(0))
			writeFile(t, switchFile, emptyBlue)
			keyReport(t, f.invoke(true, false, nil, deleteBlue), "cancel", "now|immediate", "42", "4012", "101|198.51.100.10", "606|203.0.113.16", "192.0.2.0", switchFile)
			f.fault = mode
			f.afterWrite = func() {
				if blueContent(t) != emptyBlue {
					t.Fatal("file changed before cancellation reply")
				}
				if mode == "success" || mode == "edited" || mode == "lost" {
					f.catalog = strings.ReplaceAll(f.catalog, "false", "true")
					f.detail = strings.ReplaceAll(f.detail, "false", "true")
				}
				if mode == "edited" {
					writeFile(t, switchFile, emptyBlue+"# concurrent edit\n")
				}
			}
			out := f.invoke(mode == "success", mode == "success" || mode == "edited", []string{"cancel cancellation_date=now"}, cancelBlue)
			keyReport(t, out, "42", "cancel", switchFile, "101|198.51.100.10", "606|203.0.113.16", "192.0.2.0")
			if mode == "success" && !slices.Contains(f.confirmationReads, "/vswitch/42") && !slices.Contains(f.confirmationReads, "/vswitch") {
				t.Fatal("no fresh cancellation evidence")
			}
			switch mode {
			case "lost":
				keyReport(t, out, "uncertain|unknown|confirm|verify|check")
				return
			case "edited":
				keyReport(t, out, "42", "cancel", switchFile, "manual|review|verify|check|inspect")
				if blueContent(t) != emptyBlue+"# concurrent edit\n" {
					t.Fatal("concurrent change lost")
				}
				f.catalog = "[" + switchSummary(42, 4012, true) + "]"
				f.detail = strings.ReplaceAll(f.detail, "false", "true")
				keyReport(t, f.invoke(false, false, nil, cancelBlue), "cancel|stale|inactive")
				return
			}
			if _, err := os.Stat(switchFile); !os.IsNotExist(err) {
				t.Fatal("confirmed cancellation left local file")
			}
			f.afterWrite = nil
			f.network(43, 4012, "", "")
			f.catalog = "[" + switchSummary(42, 4012, true) + "]"
			f.invoke(true, true, nil, "vswitch add blue --vlan 4012")
			f.invoke(true, true, []string{"create name=blue&vlan=4012"}, applyBlue)
			keyReport(t, blueContent(t), "provider_id: 43")
		})
	}
}

func TestHetznerVSwitchAlreadyCancelled(t *testing.T) {
	eachRobotReplies(t, func(t *testing.T, replies robotReplies) {
		f := newSwitchRobot(t)
		writeFile(t, switchFile, emptyBlue)
		f.fault = "already cancelled"
		f.afterWrite = func() {
			f.catalog = "[" + switchSummary(42, 4012, true) + "]"
			f.detail = strings.ReplaceAll(f.detail, "false", "true")
			if replies == observedReplies {
				f.catalog = "[]"
				f.detail = ""
			}
		}
		out := f.invoke(true, true, []string{"cancel cancellation_date=now"}, cancelBlue)
		keyReport(t, out, "cancelled ID 42 and removed .*"+switchFile)
		if _, err := os.Stat(switchFile); !os.IsNotExist(err) {
			t.Fatal("confirmed cancellation left local file")
		}
	})
}

func TestHetznerVSwitchExplicitVLAN(t *testing.T) {
	f := newSwitchRobot(t)
	f.invoke(true, true, nil, "vswitch add blue --vlan 4012")
	checkBlue(t, "name: blue\nvlan: 4012\nclusters: {}\nsubnets: []\n")
	if f.reads != 0 {
		t.Fatal("offline declaration contacted Robot")
	}
}

func TestHetznerVSwitchImportConflict(t *testing.T) {
	for _, tc := range []struct{ name, fields, value string }{
		{"provider ID", "provider_id: 42\nvlan: 4013\nclusters: {}", "42"},
		{"VLAN", "vlan: 4012\nclusters: {}", "4012"},
		{"cluster", "vlan: 4013\nclusters: {ci: {addresses: []}}", "ci"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSwitchRobot(t)
			writeFile(t, "topology/vswitches/red.yaml", "name: red\n"+tc.fields+"\n")
			keyReport(t, f.invoke(false, false, nil, importBlue+" --cluster ci"), `\bred\b`, `\b`+tc.value+`\b`)
		})
	}
}

func TestHetznerVSwitchCreateReusedID(t *testing.T) {
	for _, source := range []string{"cancelled predecessor", "other local network"} {
		t.Run(source, func(t *testing.T) {
			f := newSwitchRobot(t)
			writeFile(t, switchFile, "name: blue\nvlan: 4012\nclusters: {ci: {addresses: []}}\n")
			if source == "cancelled predecessor" {
				f.catalog = "[" + switchSummary(42, 4012, true) + "]"
			} else {
				f.catalog = "[]"
				writeFile(t, "topology/vswitches/red.yaml", "name: red\nprovider_id: 42\nvlan: 4013\nclusters: {}\n")
			}
			out := f.invoke(false, false, []string{"create name=blue&vlan=4012"}, applyBlue)
			keyReport(t, out, `\b42\b`, "conflict|reuse|already|bound|predecessor|cancelled|duplicate|collision|belongs")
		})
	}
}

func TestHetznerVSwitchAdditionLost(t *testing.T) {
	f := newSwitchRobot(t)
	f.network(42, 4012, f.members(1, 3, 4), "")
	writeFile(t, switchFile, sharedBlue)
	f.fault = "lost"
	out := f.invoke(false, false, []string{addBatch}, applyBlue)
	batchReport(t, out, "unattempted", removedServers...)
	batchReport(t, out, "uncertain", addedServers...)
}

func TestHetznerVSwitchAdditionInProcess(t *testing.T) {
	eachRobotReplies(t, func(t *testing.T, replies robotReplies) {
		f := newSwitchRobot(t)
		f.network(42, 4012, f.members(1, 3, 4), "")
		writeFile(t, switchFile, sharedBlue)
		f.fault = "busy"
		if replies == observedReplies {
			out := f.invoke(false, false, []string{addBatch, removeBatch}, applyBlue)
			batchReport(t, out, "queued", addedServers...)
			batchReport(t, out, "refused", removedServers...)
			return
		}
		out := f.invoke(false, false, []string{addBatch}, applyBlue)
		batchReport(t, out, "refused", addedServers...)
		batchReport(t, out, "unattempted", removedServers...)
	})
}

// The live Robot's first read after a removal still lists the server as ready.
func TestHetznerVSwitchStaleRemoval(t *testing.T) {
	f := newSwitchRobot(t)
	writeFile(t, switchFile, emptyBlue)
	f.network(42, 4012, f.members(3, 4), "")
	batchReport(t, f.invoke(true, false, []string{removeBatch}, applyBlue), "queued", removedServers...)
	f.fault = "busy"
	stale := f.invoke(false, false, []string{removeBatch}, applyBlue)
	batchReport(t, stale, "refused", removedServers...)
	keyReport(t, stale, "rerun after ready")
	f.network(42, 4012, strings.ReplaceAll(f.members(3, 4), "ready", "in process"), "")
	keyReport(t, f.invoke(true, false, nil, applyBlue), "in process")
}

func TestHetznerVSwitchMemberState(t *testing.T) {
	for _, state := range []string{"failed", "zz-state"} {
		t.Run(state, func(t *testing.T) {
			f := newSwitchRobot(t)
			writeFile(t, switchFile, ciBlue)
			f.network(42, 4013, strings.Replace(f.members(1, 4), "ready", state, 1), "")
			reason := "failed"
			if state == "zz-state" {
				reason = "unknown|invalid|unrecognized|unsupported"
			}
			for _, cmd := range []string{syncBlue, applyBlue} {
				keyReport(t, f.invoke(false, false, nil, cmd), reason, "status|state|202|203.0.113.11")
			}
		})
	}
}

func TestHetznerVSwitchCancellationEvidence(t *testing.T) {
	for _, mode := range []string{"gone", "reused name", "list failed", "list incomplete", "null list", "list truncated", "still listed", "detail failed", "wrong 404", "active", "wrong name", "wrong ID", "incomplete detail", "replacement file"} {
		t.Run(mode, func(t *testing.T) {
			f := newSwitchRobot(t)
			writeFile(t, switchFile, emptyBlue)
			f.fault = mode
			var replacement os.FileInfo
			f.afterWrite = func() {
				active := f.detail
				f.detail = ""
				f.catalog = "[]"
				switch mode {
				case "reused name":
					f.catalog = "[" + switchSummary(43, 4012, false) + "]"
				case "list incomplete":
					f.catalog = `[{"name":"blue","vlan":4012,"cancelled":false}]`
				case "null list":
					f.catalog = "null"
				case "list truncated":
					f.catalog = "[" + switchSummary(43, 4012, false) + ","
				case "still listed":
					f.catalog = "[" + switchSummary(42, 4012, false) + "]"
				case "active":
					f.detail = active
				case "wrong name", "wrong ID", "replacement file":
					f.detail = strings.ReplaceAll(active, "false", "true")
					f.catalog = "[" + switchSummary(42, 4012, true) + "]"
					if mode == "wrong name" {
						f.detail = strings.ReplaceAll(f.detail, "blue", "red")
						f.catalog = strings.ReplaceAll(f.catalog, "blue", "red")
					}
					if mode == "wrong ID" {
						f.detail = strings.ReplaceAll(f.detail, `"id":42`, `"id":43`)
						f.catalog = "[" + switchSummary(43, 4012, true) + "]"
					}
					if mode == "replacement file" {
						writeFile(t, switchFile+".new", emptyBlue)
						if err := os.Rename(switchFile+".new", switchFile); err != nil {
							t.Fatal(err)
						}
						info, err := os.Stat(switchFile)
						if err != nil {
							t.Fatal(err)
						}
						replacement = info
					}
				case "incomplete detail":
					f.detail = `{"id":42,"name":"blue"}`
				}
			}
			success := mode == "gone" || mode == "reused name"
			out := f.invoke(success, success, []string{"cancel cancellation_date=now"}, cancelBlue)
			if success {
				if !slices.Contains(f.confirmationReads, "/vswitch/42") || !slices.Contains(f.confirmationReads, "/vswitch") {
					t.Fatalf("missing fresh disappearance evidence: %v", f.confirmationReads)
				}
				if _, err := os.Stat(switchFile); !os.IsNotExist(err) {
					t.Fatal("confirmed disappearance left local file")
				}
			} else {
				keyReport(t, out, "42", "uncertain|unknown|unconfirmed|verify|check|manual|inspect|review|cannot confirm|could not confirm|not confirmed|changed|preserv|kept")
				if replacement != nil {
					info, err := os.Stat(switchFile)
					if err != nil || !os.SameFile(info, replacement) {
						t.Fatal("replacement declaration was removed or rewritten")
					}
				}
			}
		})
	}
}
