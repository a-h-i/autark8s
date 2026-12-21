// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"fmt"
	"io"
	"net/http"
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
