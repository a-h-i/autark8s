// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

type switchListReply struct {
	*switchRobot
	body string
}

func (f switchListReply) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method == "GET" && req.URL.Path == "/vswitch" && (len(f.writes) > 0 || f.catalog == "[]") {
		return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(f.body)), Request: req}, nil
	}
	return f.switchRobot.RoundTrip(req)
}

func TestSwitchEmptyCollection(t *testing.T) {
	const missing = `{"error":{"code":"NOT_FOUND","status":404}}`
	for _, body := range []string{missing, `{"error":{"code":"NOT_FOUND","status":403}}`, `{"error":{"code":"OTHER","status":404}}`, "{", "null"} {
		t.Run(body, func(t *testing.T) {
			f := newSwitchRobot(t)
			f.catalog = "[]"
			http.DefaultTransport = switchListReply{f, body}
			writeFile(t, switchFile, "name: blue\nvlan: 4012\nclusters: {}\n")
			if body != missing {
				keyReport(t, f.invoke(false, false, nil, applyBlue), "404")
				return
			}
			keyReport(t, f.invoke(true, false, nil, "hetzner vswitch list"), "no robot vswitch")
			keyReport(t, f.invoke(false, false, nil, "hetzner vswitch status blue"), "no active")
			keyReport(t, f.invoke(true, false, nil, syncBlue), "create")
			f.invoke(true, true, []string{"create name=blue&vlan=4012"}, applyBlue)
			f.network(42, 4012, "", "")
			f.afterWrite = func() { f.detail = "" }
			keyReport(t, f.invoke(false, false, []string{"cancel cancellation_date=now"}, cancelBlue), "unconfirmed")
		})
	}
}

func TestSwitchFailedStatus(t *testing.T) {
	f := newSwitchRobot(t)
	f.network(42, 4012, strings.Replace(f.members(1, 2), "ready", "failed", 1), "")
	keyReport(t, f.invoke(false, false, nil, "hetzner vswitch status blue"), "202.*failed", "404.*ready")
}

func TestSwitchConcurrentCreateEdit(t *testing.T) {
	f := newSwitchRobot(t)
	f.catalog = "[]"
	const file = "name: blue\nvlan: 4012\nclusters: {ci: {addresses: []}}\n"
	writeFile(t, switchFile, file)
	f.afterWrite = func() { writeFile(t, switchFile, file+"# edited\n") }
	keyReport(t, f.invoke(false, true, []string{"create name=blue&vlan=4012"}, applyBlue), "42", "verify")
	if got := blueContent(t); got != file+"# edited\n" {
		t.Fatal(got)
	}
}

func TestSwitchUnsafeInput(t *testing.T) {
	for _, raw := range []string{"clusters: {<<: {}}", "clusters: {}\n---\nclusters: {}", "clusters: {}\nclusters: {}", "clusters: {ci: {addresses: null}}", "clusters: {}\nsubnets: [null]"} {
		t.Run(raw, func(t *testing.T) {
			f := newSwitchRobot(t)
			writeFile(t, switchFile, boundBlue+raw+"\n")
			keyReport(t, f.invoke(false, false, nil, cancelBlue), "blue.yaml")
		})
	}
}

func TestSwitchIncompleteMember(t *testing.T) {
	f := newSwitchRobot(t)
	writeFile(t, switchFile, emptyBlue)
	f.network(42, 4012, f.members(0)+",{}", "")
	keyReport(t, f.invoke(false, false, nil, applyBlue), "invalid")
}

func TestSwitchCreateSaveFailure(t *testing.T) {
	f := newSwitchRobot(t)
	f.catalog = "[]"
	writeFile(t, switchFile, "name: blue\nvlan: 4012\nclusters: {}\n")
	f.afterWrite = func() {
		if err := os.Rename(switchFile, switchFile+".bak"); err != nil {
			t.Fatal(err)
		}
	}
	out, err := runIn(t, nil, strings.Fields(applyBlue)...)
	if err == nil {
		t.Fatal("missing save failure")
	}
	keyReport(t, out+err.Error(), "42", "verify")
}

func TestSwitchPartialHostList(t *testing.T) {
	for _, hosts := range []string{"[host-1,null]", "[host-1, host-1]", "[host-1,{}]"} {
		t.Run(hosts, func(t *testing.T) {
			f := newSwitchRobot(t)
			f.network(42, 4012, f.members(0, 1), "")
			writeFile(t, switchFile, ciBlue)
			writeFile(t, "topology/clusters/ci.yaml", "name: ci\nhosts: "+hosts+"\n")
			keyReport(t, f.invoke(false, false, nil, applyBlue), "host|ci")
		})
	}
}

func TestSwitchBatchNoDuplicateInventory(t *testing.T) {
	f := newSwitchRobot(t)
	f.network(42, 4012, f.members(1, 4), "")
	writeFile(t, switchFile, ciBlue)
	f.servers[3].ip = f.servers[4].ip
	keyReport(t, f.invoke(false, false, nil, applyBlue), "ambiguous")
}

func TestSwitchMismatchedSibling(t *testing.T) {
	f := newSwitchRobot(t)
	f.network(42, 4012, f.members(0), "")
	writeFile(t, switchFile, emptyBlue)
	writeFile(t, "topology/vswitches/red.yaml", emptyBlue)
	keyReport(t, f.invoke(false, false, nil, applyBlue), "red")
}

func TestSwitchDeletionDuringProcessing(t *testing.T) {
	for _, state := range []string{"failed", "in process"} {
		t.Run(state, func(t *testing.T) {
			f := newSwitchRobot(t)
			f.network(42, 4012, strings.Replace(f.members(1), "ready", state, 1), "")
			writeFile(t, switchFile, emptyBlue)
			keyReport(t, f.invoke(false, false, nil, cancelBlue), state, "202")
		})
	}
}

func TestSwitchDisagreeingIdentity(t *testing.T) {
	f := newSwitchRobot(t)
	f.network(42, 4012, f.members(4), "")
	writeFile(t, switchFile, ciBlue)
	writeFile(t, "topology/clusters/ci.yaml", "name: ci\nhosts: [host-2]\n")
	f.host("host-2", "198.51.100.10", 202)
	keyReport(t, f.invoke(false, false, nil, applyBlue), "host-2", "202", "198.51.100.10", "disagree")
}

func TestSwitchCreateWithUnusedSubnet(t *testing.T) {
	f := newSwitchRobot(t)
	f.catalog = "[]"
	writeFile(t, switchFile, "name: blue\nvlan: 4012\nclusters: {}\nsubnets: ["+switchSubnet(0)+"]\n")
	keyReport(t, f.invoke(true, false, nil, syncBlue), "192.0.2.0")
	f.invoke(true, true, []string{"create name=blue&vlan=4012"}, applyBlue)
	checkBlue(t, emptyBlue+"subnets: []\n")
}
