// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/project"
)

// answer makes Robot give the body to every request of the test.
func answer(t *testing.T, body string) {
	t.Helper()
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = robotReply{200, body}
}

func TestAVSwitchReplyIsRefusedForEachPartItLacks(t *testing.T) {
	const (
		members = `[{"server_number":101,"server_ip":"198.51.100.10","status":"ready"},{"server_number":202,"server_ip":"198.51.100.11","status":"failed"}]`
		subnet  = `{"ip":"203.0.113.0","mask":28,"gateway":"203.0.113.1"}`
		whole   = `{"id":42,"vlan":4012,"name":"blue","cancelled":false,"subnet":[` + subnet + `],"server":` + members + `}`
		partial = "incomplete Robot vSwitch identity, server or subnet list"
		member  = "invalid or duplicate Robot member"
	)
	for name, tc := range map[string]struct{ old, new, want string }{
		"the whole reply":             {"", "", ""},
		"an empty subnet list":        {subnet, "", ""},
		"no name":                     {`"blue"`, `" "`, partial},
		"a name with a control code":  {`"blue"`, `"bl\u001bue"`, partial},
		"no cancellation state":       {`"cancelled":false,`, "", partial},
		"no server list":              {`,"server":` + members, "", partial},
		"no subnet list":              {`"subnet":[` + subnet + `],`, "", partial},
		"a subnet without an address": {`"ip":"203.0.113.0",`, "", partial},
		"a subnet without a mask":     {`"mask":28,`, "", partial},
		"a subnet without a gateway":  {`,"gateway":"203.0.113.1"`, "", partial},
		"a member without a number":   {`"server_number":101,`, "", member},
		"a member without an address": {`"server_ip":"198.51.100.10",`, "", member},
		"two members of one number":   {`:202`, `:101`, member},
		"two members of one address":  {"100.11", "100.10", member},
		"a member in a new state":     {`"failed"`, `"parked"`, "unknown status for server 202"},
		"another vSwitch":             {`"id":42`, `"id":43`, "vSwitch ID 42 mismatch"},
	} {
		answer(t, strings.Replace(whole, tc.old, tc.new, 1))
		got := ""
		if _, err := (robot{}).detail(t.Context(), 42); err != nil {
			got = err.Error()
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

func TestAListOfVSwitchesWithOneIDTwiceIsRefused(t *testing.T) {
	const row = `{"id":42,"vlan":4012,"name":"blue","cancelled":false}`
	answer(t, "["+row+","+strings.Replace(row, "blue", "green", 1)+"]")
	if _, err := (robot{}).switches(t.Context(), false); err == nil || err.Error() != "invalid or duplicate Robot vSwitch identity" {
		t.Errorf("got %v", err)
	}
}

func TestAServerListIsRefusedForEachPartItLacks(t *testing.T) {
	for body, want := range map[string]string{
		`[{"server":{"server_number":101,"server_ip":null,"cancelled":false}}]`: "",
		`null`: "missing Robot inventory",
		`[{"server":{"server_ip":"198.51.100.10","cancelled":false}}]`:                  "invalid Robot server",
		`[{"server":{"server_number":101,"server_ip":"198.51.100.10"}}]`:                "invalid Robot server",
		`[{"server":{"server_number":101,"server_ip":"198.51.100","cancelled":false}}]`: "invalid Robot server",
	} {
		answer(t, body)
		got := ""
		if _, err := (robot{}).servers(t.Context()); err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", body, got, want)
		}
	}
}

func TestARescueReplyWithoutAStateIsUnknown(t *testing.T) {
	for body, want := range map[string]string{`{"rescue":{}}`: "unknown", `{"rescue":{"active":false}}`: "not armed", `{"rescue":{"active":true}}`: "armed for the next boot"} {
		answer(t, body)
		if got, err := (robot{}).rescue(t.Context(), 101); err != nil || got != want {
			t.Errorf("%s: got %q, %v, want %q", body, got, err, want)
		}
	}
}

func TestSyncRefusesAMemberThatTheInventoryContradicts(t *testing.T) {
	a, b := server{Number: 101, IP: addressA}, server{Number: 202, IP: addressB}
	for name, tc := range map[string]struct {
		servers []server
		want    string
	}{
		"two servers without an address": {[]server{a, {Number: 303}, {Number: 404}}, ""},
		"another address":                {[]server{{Number: 101, IP: addressB}}, "server 101 address 198.51.100.10 disagrees with Robot inventory"},
		"a number listed twice":          {[]server{a, b, {Number: 202, IP: "198.51.100.12"}}, "ambiguous Robot server 202 or address 198.51.100.12"},
		"an address listed twice":        {[]server{a, b, {Number: 303, IP: addressB}}, "ambiguous Robot server 303 or address 198.51.100.11"},
	} {
		n := network{Server: []member{{Number: 101, IP: addressA, Status: "ready"}}}
		got := ""
		if _, err := differences(io.Discard, n, tc.servers, map[int]string{101: "atlas"}); err != nil {
			got = err.Error()
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

func TestARescueByAddressNamesOnlyTheHostThere(t *testing.T) {
	hosts := []identity{{Name: "atlas", Address: addressA, Region: "fsn1.hetzner", ServerNumber: 101}}
	servers := []server{{Number: 101, IP: addressA}, {Number: 202, IP: addressB}}
	for address, want := range map[string]string{addressA: "atlas", addressB: ""} {
		if _, name, err := rescueTarget(hosts, servers, address); err != nil || name != want {
			t.Errorf("%s: got the host %q, %v, want %q", address, name, err, want)
		}
	}
}

func TestARobotKeyThatIsNoKeyIsRefused(t *testing.T) {
	encoded := func(blob string) string { return base64.StdEncoding.EncodeToString([]byte(blob)) }
	const fp = "00:11:22:33:44:55:66:77:88:99:aa:bb:cc:dd:ee:ff"
	for name, tc := range map[string]struct {
		key  robotKey
		want string
	}{
		"a key":                 {robotKey{"ada", fp, "ssh-x " + encoded("\x00\x00\x00\x05ssh-xkey")}, ""},
		"no name":               {robotKey{"", fp, "ssh-x " + encoded("\x00\x00\x00\x05ssh-xkey")}, "invalid or incomplete Robot key inventory"},
		"only a type":           {robotKey{"ada", fp, "ssh-x"}, "incomplete Robot key data"},
		"another type's key":    {robotKey{"ada", fp, "ssh-y " + encoded("\x00\x00\x00\x05ssh-xkey")}, "invalid Robot key data"},
		"a type and no key":     {robotKey{"ada", fp, "ssh-x " + encoded("\x00\x00\x00\x05ssh-x")}, "invalid Robot key data"},
		"a key that breaks off": {robotKey{"ada", fp, "ssh-x " + encoded("\x00\x00\x00\x05ssh-xkey") + "*"}, "invalid Robot key data"},
	} {
		got := ""
		if _, _, err := compareKeys([]project.AdminSSHKey{}, []keyRow{{tc.key}}); err != nil {
			got = err.Error()
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}
