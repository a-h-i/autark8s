// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
)

type robotAddressFixture struct {
	*robotReads
	field string
}

func (f robotAddressFixture) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := f.robotReads.RoundTrip(r)
	if err == nil && r.URL.Path == "/server" {
		resp.Body.Close()
		inventory := strings.Replace(robotInventory, `"server_ip":"203.0.113.11",`, f.field, 1)
		resp.Body = io.NopCloser(strings.NewReader(inventory))
	}
	return resp, err
}

func robotWithAddress(t *testing.T, field string) *robotReads {
	t.Helper()
	f := newRobotReads(t)
	http.DefaultTransport = robotAddressFixture{f, field}
	return f
}

func TestHetznerReadsMissingIPv4(t *testing.T) {
	for name, field := range map[string]string{"absent": "", "null": `"server_ip":null,`, "empty": `"server_ip":"",`} {
		t.Run(name+"/list", func(t *testing.T) {
			f := robotWithAddress(t, field)
			out, err := f.query([]string{"198.51.100.10", "203.0.113.14"}, "list")
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			for line := range strings.Lines(out) {
				fields := strings.Fields(line)
				if !slices.Contains(fields, "202") {
					continue
				}
				count++
				if len(fields) < 5 || fields[1] != "-" || !slices.Equal(fields[len(fields)-2:], []string{"not", "checked"}) {
					t.Errorf("want IP - and SYSTEM not checked for 202, got %s", line)
				}
			}
			if count != 1 {
				t.Errorf("want server 202 once, got %s", out)
			}
		})
		t.Run(name+"/list with a host file", func(t *testing.T) {
			f := robotWithAddress(t, field)
			f.host("host-2", "198.51.100.11", 202)
			out, err := f.query([]string{"198.51.100.10", "203.0.113.14"}, "list")
			if err != nil {
				t.Fatal(err)
			}
			var rows [][]string
			for line := range strings.Lines(out) {
				if fields := strings.Fields(line); slices.Contains(fields, "202") || slices.Contains(fields, "host-2") {
					rows = append(rows, fields)
				}
			}
			if len(rows) != 1 || rows[0][0] != "known" || !slices.Contains(rows[0], "202") || !slices.Contains(rows[0], "host-2") {
				t.Errorf("want server 202 and host-2 in one known row, got %s", out)
			}
		})
		t.Run(name+"/unrelated", func(t *testing.T) {
			f := robotWithAddress(t, field)
			f.rescueID = 101
			out, err := f.query([]string{"198.51.100.10"}, "status", "host-1")
			if err != nil || !regexp.MustCompile(`(?im)^SERVER\s+101\b`).MatchString(out) {
				t.Fatalf("want status of server 101, got %s %v", out, err)
			}
		})
		for _, args := range [][]string{{"status", "host-1"}, {"status", "host-1", "--no-ssh"}} {
			t.Run(name+"/"+strings.Join(args, " "), func(t *testing.T) {
				f := robotWithAddress(t, field)
				f.host("host-1", "198.51.100.10", 202)
				out, err := f.query(nil, args...)
				msg := strings.ToLower(out + fmt.Sprint(err))
				if err == nil || !strings.Contains(msg, "ipv4") || !regexp.MustCompile(`no\b|missing|unsupported|not supported|without|requires?\b|unavailable|lacks?\b|only supports?`).MatchString(msg) {
					t.Fatalf("want missing IPv4 refusal for server 202, got %s", msg)
				}
			})
		}
	}
}

func TestHetznerReadsMalformedIPv4(t *testing.T) {
	f := robotWithAddress(t, `"server_ip":"999.0.0.1",`)
	out, err := f.query(nil, "list")
	if err == nil || !regexp.MustCompile(`(?i)invalid Robot server|server_ip|address|ipv4|999\.0\.0\.1`).MatchString(out+fmt.Sprint(err)) {
		t.Fatalf("want invalid address refusal, got %s %v", out, err)
	}
}
