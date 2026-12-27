// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type robotReply struct {
	status int
	body   string
}

func (r robotReply) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: r.status, Body: io.NopCloser(strings.NewReader(r.body)), Request: req}, nil
}

func TestRobotStatusByOperation(t *testing.T) {
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/key", 200}, {"GET", "/server", 200}, {"POST", "/server/1", 200}, {"POST", "/key", 201},
	} {
		for _, status := range []int{200, 201} {
			http.DefaultTransport = robotReply{status, "{}"}
			err := (robot{}).request(t.Context(), tc.method, tc.path, nil, &struct{}{})
			if (err == nil) != (status == tc.want) {
				t.Errorf("%s %s status %d: %v", tc.method, tc.path, status, err)
			}
		}
	}
}

func TestRobotKeyListRequiresEvidence(t *testing.T) {
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	for _, reply := range []robotReply{
		{404, "{}"}, {404, `{"error":{"code":"NOT_FOUND","status":403}}`}, {404, `{"error":{"status":404,"code":"OTHER"}}`},
		{200, "null"}, {200, "[]{}"}, {200, "[]" + strings.Repeat(" ", 8<<20)}, {302, "[]"},
	} {
		http.DefaultTransport = reply
		if _, err := (robot{}).keyList(t.Context()); err == nil {
			t.Errorf("accepted %d %.50s", reply.status, reply.body)
		}
	}
	http.DefaultTransport = robotReply{200, "[]"}
	if _, err := (robot{}).keyList(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestRobotKeyErrors(t *testing.T) {
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	for status, code := range map[int]string{409: "KEY_ALREADY_EXISTS", 500: "KEY_CREATE_FAILED", 400: "UNKNOWN_SENTINEL"} {
		http.DefaultTransport = robotReply{status, `{"error":{"code":"` + code + `","message":"raw-sentinel"}}`}
		err := (robot{}).request(t.Context(), "POST", "/key", nil, &keyRow{})
		if err == nil || strings.Contains(err.Error(), "raw-sentinel") || strings.Contains(err.Error(), code) != (status != 400) {
			t.Errorf("status %d: %v", status, err)
		}
	}
}

func TestSwitchResponseEvidence(t *testing.T) {
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	for _, tc := range []struct {
		method, path string
		status       int
		body         string
		ok           bool
	}{
		{"POST", "/vswitch", 201, "{}", true}, {"POST", "/vswitch", 200, "{}", true}, {"POST", "/vswitch", 202, "{}", false},
		{"DELETE", "/vswitch/42", 204, "", true}, {"DELETE", "/vswitch/42", 200, "", true}, {"DELETE", "/vswitch/42", 200, "{}", false}, {"DELETE", "/vswitch/42", 201, "", false},
		{"POST", "/vswitch/42/server", 201, "", true}, {"POST", "/vswitch/42/server", 201, "{}", false}, {"POST", "/vswitch/42/server", 202, "", false},
	} {
		http.DefaultTransport = robotReply{tc.status, tc.body}
		var target any
		if tc.path == "/vswitch" {
			target = &struct{}{}
		}
		err := (robot{}).request(t.Context(), tc.method, tc.path, nil, target)
		if (err == nil) != tc.ok {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}

func TestARobotVSwitchHasAVLANInTheRange(t *testing.T) {
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	for vlan, ok := range map[int]bool{3999: false, 4000: true, 4091: true, 4092: false} {
		http.DefaultTransport = robotReply{200, fmt.Sprintf(`[{"id":42,"vlan":%d,"name":"blue","cancelled":false}]`, vlan)}
		_, err := (robot{}).switches(t.Context(), false)
		if ok && err != nil || !ok && (err == nil || err.Error() != "invalid or duplicate Robot vSwitch identity") {
			t.Errorf("vlan %d: %v", vlan, err)
		}
	}
}

func TestRobotSaysWhyNoReplyCame(t *testing.T) {
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/slow":
			<-r.Context().Done()
		case "/cut":
			panic(http.ErrAbortHandler)
		case "/half":
			w.Header().Set("Content-Length", "100")
			fmt.Fprint(w, "raw-sentinel")
		}
	}))
	server.Config.ErrorLog = nil
	server.StartTLS()
	t.Cleanup(server.Close)
	trusting := server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	trusting.ServerName = "example.com"
	to := func(address string) func(context.Context, string, string) (net.Conn, error) {
		return func(ctx context.Context, network, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, network, address)
		}
	}
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	unknown := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host"}}
	}}
	reached := &http.Transport{DialContext: to(server.Listener.Addr().String()), TLSClientConfig: trusting}
	for _, tc := range []struct {
		name, path string
		transport  *http.Transport
		limit      time.Duration
		want       string
	}{
		{"name", "/server", unknown, time.Minute, "Robot GET /server failed: cannot resolve robot-ws.your-server.de"},
		{"refused", "/server", &http.Transport{DialContext: to(closed.Addr().String())}, time.Minute, "Robot GET /server failed: cannot connect to robot-ws.your-server.de"},
		{"certificate", "/server", &http.Transport{DialContext: to(server.Listener.Addr().String())}, time.Minute, "Robot GET /server failed: the certificate of robot-ws.your-server.de is not trusted"},
		{"slow", "/slow", reached, 200 * time.Millisecond, "Robot GET /slow failed: timed out"},
		{"cut", "/cut", reached, time.Minute, "Robot GET /cut failed: the connection broke"},
		{"half", "/half", reached, time.Minute, "cannot read Robot /half: the connection broke"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			http.DefaultTransport = tc.transport
			ctx, cancel := context.WithTimeout(t.Context(), tc.limit)
			defer cancel()
			err := (robot{"user-sentinel", "password-sentinel"}).get(ctx, tc.path, &struct{}{})
			if err == nil || err.Error() != tc.want {
				t.Fatalf("got %v, want %s", err, tc.want)
			}
		})
	}
}
