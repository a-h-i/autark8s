// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"unicode"
)

type robotText struct{ next http.RoundTripper }

func (r robotText) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Path != "/server" {
		return r.next.RoundTrip(req)
	}
	text := `x\u001b[2K\u001b]0;t\u0007\u202e\nknown      203.0.113.66     999`
	body := `[{"server":{"server_number":101,"server_ip":"198.51.100.10","server_name":"` + text + `","product":"` + text + `","dc":"` + text + `","status":"` + text + `","paid_until":"` + text + `","cancelled":false}}]`
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

func TestHetznerHostReadsPrintNoControlCharactersFromRobot(t *testing.T) {
	for name, args := range map[string][]string{"list": {"list"}, "status": {"status", "host-1", "--no-ssh"}} {
		t.Run(name, func(t *testing.T) {
			f := newRobotReads(t)
			f.rescueID = 101
			http.DefaultTransport = robotText{f}
			var ssh []string
			if name == "list" {
				ssh = []string{"198.51.100.10"}
			}
			out, err := f.query(ssh, args...)
			if err != nil {
				t.Fatal(err)
			}
			if strings.ContainsFunc(out, func(r rune) bool { return r != '\n' && !unicode.IsPrint(r) }) || strings.Contains(out, "\nknown      203.0.113.66") {
				t.Errorf("Robot's text reached the terminal as it came: %q", out)
			}
			if !strings.Contains(out, "x?[2K?]0;t???known      203.0.113.66     999") {
				t.Errorf("Robot's text is not shown with its control characters replaced: %q", out)
			}
		})
	}
}
