// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package netd

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
	"sync"
)

// serve runs the daemon's server on a socket of the test's own and returns the socket and the channel Serve ends on.
func serve(t *testing.T, sys System, idle time.Duration) (string, <-chan error) {
	t.Helper()
	return serveWithin(t, sys, Limits{Idle: idle, Read: time.Minute, Connections: 32})
}

// serveWithin is serve with every limit set by the test.
func serveWithin(t *testing.T, sys System, limits Limits) (string, <-chan error) {
	t.Helper()
	socket := filepath.Join(t.TempDir(), "net.sock")
	listener, err := net.Listen("unix", socket)
	must(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- Serve(ctx, listener, NewHandler(NewManager(sys)), limits) }()
	t.Cleanup(cancel)
	return socket, ended
}

func TestTheRequestsOverTheSocket(t *testing.T) {
	sys := newFakeSystem()
	socket, _ := serve(t, sys, time.Minute)
	client := protocol.NewNetClient(socket)
	ctx := context.Background()

	network, err := client.CreateNetwork(ctx, 0, networkSpec("198.51.100.1/24"))
	must(t, err)
	if network.Name != "a8s0" {
		t.Errorf("the network is %+v", network)
	}
	uplink, err := client.CreateUplink(ctx, 0, 1)
	must(t, err)
	if want := (protocol.Uplink{Network: 0, Host: 1, Name: "a8s0-h1", UID: uint32(os.Getuid())}); uplink != want {
		t.Errorf("the uplink is %+v, want %+v: its user comes from the socket's peer", uplink, want)
	}
	vswitch, err := client.CreateVSwitch(ctx, 0, 4000, vswitchSpec("192.0.2.1/29"))
	must(t, err)
	if vswitch.Name != "a8s0.4000" {
		t.Errorf("the vSwitch is %+v", vswitch)
	}
	must(t, client.Attach(ctx, 0, 4000, 1))
	if !reflect.DeepEqual(sys.portVLANs["a8s0-h1"], []int{4000}) {
		t.Errorf("after attaching, the tap carries %v", sys.portVLANs)
	}
	must(t, client.Detach(ctx, 0, 4000, 1))
	if len(sys.portVLANs["a8s0-h1"]) != 0 {
		t.Errorf("after detaching, the tap carries %v", sys.portVLANs)
	}
	route, err := client.RouteDomain(ctx, 0, "dev.internal", resolverSpec("198.51.100.1:5354"))
	must(t, err)
	if !reflect.DeepEqual(route.Domains, []string{"dev.internal"}) {
		t.Errorf("the route is %+v", route)
	}
	_, err = client.CreateNetwork(ctx, 0, networkSpec("198.51.100.1/24", "203.0.113.1/26"))
	must(t, err)
	_, err = client.CreateNetwork(ctx, 0, networkSpec("198.51.100.1/24"))
	must(t, err)
	if got := sys.links["a8s0"].Addresses; !reflect.DeepEqual(got, prefixes("198.51.100.1/24")) {
		t.Errorf("after the gateway's removal, the bridge holds %v", got)
	}
	must(t, client.RemoveDomain(ctx, 0, "dev.internal"))
	if _, routed := sys.routing["a8s0"]; routed {
		t.Errorf("after removing the domain, the bridge routes %+v", sys.routing["a8s0"])
	}
	must(t, client.RemoveVSwitch(ctx, 0, 4000))
	must(t, client.RemoveUplink(ctx, 0, 1))
	if names := slices.Collect(maps.Keys(sys.links)); !reflect.DeepEqual(names, []string{"a8s0"}) {
		t.Errorf("after removing the vSwitch and the uplink, the links are %v", names)
	}
	must(t, client.RemoveNetwork(ctx, 0))
	if len(sys.links) != 0 {
		t.Errorf("links left after removal: %v", sys.links)
	}
}

func TestARefusalReachesTheClientAsItsCode(t *testing.T) {
	socket, _ := serve(t, newFakeSystem(), time.Minute)
	_, err := protocol.NewNetClient(socket).CreateNetwork(context.Background(), 0, networkSpec("8.8.8.1/24"))
	wantError(t, err, protocol.CodeRefused, "outside the private and documentation ranges")
}

func TestTheServerTakesNothingButItsRequests(t *testing.T) {
	socket, _ := serve(t, newFakeSystem(), time.Minute)
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
	}}
	cases := []struct {
		name, method, path, body string
		status                   int
		reason                   string
	}{
		{name: "reading a network", method: "GET", path: "/v1/networks/0", status: http.StatusMethodNotAllowed},
		{name: "changing an uplink", method: "PATCH", path: "/v1/networks/0/uplinks/1", status: http.StatusMethodNotAllowed},
		{name: "another version", method: "PUT", path: "/v2/networks/0", body: `{}`, status: http.StatusNotFound},
		{name: "a path beside the requests", method: "PUT", path: "/v1/commands", body: `{}`, status: http.StatusNotFound},
		{name: "a name where a number goes", method: "PUT", path: "/v1/networks/a8s0", body: `{"gateways":["198.51.100.1/24"]}`, status: http.StatusBadRequest, reason: "not a number"},
		{name: "a number written another way", method: "PUT", path: "/v1/networks/+0", body: `{"gateways":["198.51.100.1/24"]}`, status: http.StatusBadRequest, reason: "not a number"},
		{name: "a field the request does not have", method: "PUT", path: "/v1/networks/0", body: `{"gateways":["198.51.100.1/24"],"name":"eth0"}`, status: http.StatusBadRequest, reason: "unknown field"},
		{name: "a gateway that is not an address", method: "PUT", path: "/v1/networks/0", body: `{"gateways":["eth0; reboot"]}`, status: http.StatusBadRequest, reason: "the request's body"},
		{name: "no body", method: "PUT", path: "/v1/networks/0", status: http.StatusBadRequest, reason: "the request's body"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			request, err := http.NewRequest(c.method, "http://autark8s-dev"+c.path, strings.NewReader(c.body))
			must(t, err)
			response, err := client.Do(request)
			must(t, err)
			defer response.Body.Close()
			body, _ := io.ReadAll(response.Body)
			if response.StatusCode != c.status || !strings.Contains(string(body), c.reason) {
				t.Errorf("got HTTP %d %s, want %d with %q", response.StatusCode, body, c.status, c.reason)
			}
		})
	}
}

func TestServeEndsOnceNoConnectionIsOpen(t *testing.T) {
	socket, ended := serve(t, newFakeSystem(), 50*time.Millisecond)
	_, err := protocol.NewNetClient(socket).CreateNetwork(context.Background(), 0, networkSpec("198.51.100.1/24"))
	must(t, err)
	select {
	case err := <-ended:
		must(t, err)
	case <-time.After(30 * time.Second):
		t.Fatal("the server still runs 30 seconds after its last connection closed")
	}
}

func TestServeStaysWhileAConnectionIsOpen(t *testing.T) {
	socket, ended := serve(t, newFakeSystem(), 50*time.Millisecond)
	conn, err := net.Dial("unix", socket)
	must(t, err)
	defer conn.Close()
	time.Sleep(500 * time.Millisecond)
	select {
	case err := <-ended:
		t.Fatalf("the server ended with a connection open: %v", err)
	default:
	}
	_, err = protocol.NewNetClient(socket).CreateNetwork(context.Background(), 0, networkSpec("198.51.100.1/24"))
	must(t, err)
}

func TestARequestWhoseBodyNeverComesIsCutOff(t *testing.T) {
	socket, _ := serveWithin(t, newFakeSystem(), Limits{Idle: time.Minute, Read: 200 * time.Millisecond, Connections: 32})
	conn, err := net.Dial("unix", socket)
	must(t, err)
	defer conn.Close()
	_, err = conn.Write([]byte("PUT /v1/networks/0 HTTP/1.1\r\nHost: autark8s-dev\r\nContent-Length: 100\r\n\r\n{"))
	must(t, err)
	must(t, conn.SetReadDeadline(time.Now().Add(30*time.Second)))
	answer, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("the server kept the connection open: %v", err)
	}
	if !strings.Contains(string(answer), "400 Bad Request") || !strings.Contains(string(answer), "the request's body") {
		t.Errorf("the server answered %q", answer)
	}
}

func TestAConnectionOverTheLimitIsClosed(t *testing.T) {
	socket, _ := serveWithin(t, newFakeSystem(), Limits{Idle: time.Minute, Read: time.Minute, Connections: 2})
	var held []net.Conn
	for range 2 {
		conn, err := net.Dial("unix", socket)
		must(t, err)
		defer conn.Close()
		_, err = conn.Write([]byte("PUT /v1/networks/0 HTTP/1.1\r\n"))
		must(t, err)
		held = append(held, conn)
	}
	extra, err := net.Dial("unix", socket)
	must(t, err)
	defer extra.Close()
	must(t, extra.SetReadDeadline(time.Now().Add(30*time.Second)))
	if _, err := extra.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("the third connection was not closed: %v", err)
	}
	for _, conn := range held {
		must(t, conn.SetReadDeadline(time.Now().Add(200*time.Millisecond)))
		if _, err := conn.Read(make([]byte, 1)); !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("a connection within the limit was closed: %v", err)
		}
	}
}

func TestARequestWithNoKnownCallerIsRefused(t *testing.T) {
	sys := newFakeSystem()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("PUT", "/v1/networks/0", strings.NewReader(`{"gateways":["198.51.100.1/24"]}`))
	NewHandler(NewManager(sys)).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden || !strings.Contains(recorder.Body.String(), "the caller's user is not known") {
		t.Errorf("got HTTP %d %s", recorder.Code, recorder.Body)
	}
	if len(sys.links) != 0 {
		t.Errorf("links were made: %v", sys.links)
	}
}

func TestALogLineCannotBeForgedThroughThePath(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	request := httptest.NewRequest("GET", "/x%0APUT%20/v1/networks/0%20uid=0:%20200", nil)
	NewHandler(NewManager(newFakeSystem())).ServeHTTP(httptest.NewRecorder(), request)
	if lines := strings.Count(logged.String(), "\n"); lines != 1 {
		t.Errorf("one request logged %d lines:\n%s", lines, logged.String())
	}
}

func TestACallerThatLeavesDoesNotCutItsRequestShort(t *testing.T) {
	sys := newFakeSystem()
	entered, release := make(chan struct{}), make(chan struct{})
	socket, _ := serve(t, sys, time.Minute)
	client := protocol.NewNetClient(socket)
	ctx := context.Background()
	_, err := client.CreateNetwork(ctx, 0, protocol.NetworkSpec{Gateways: prefixes("198.51.100.1/24")})
	must(t, err)
	_, err = client.CreateUplink(ctx, 0, 1)
	must(t, err)
	var once sync.Once
	sys.before = func(ctx context.Context, _ string) error {
		once.Do(func() {
			close(entered)
			<-release
		})
		return ctx.Err()
	}

	conn, err := net.Dial("unix", socket)
	must(t, err)
	_, err = conn.Write([]byte("DELETE /v1/networks/0 HTTP/1.1\r\nHost: autark8s-dev\r\n\r\n"))
	must(t, err)
	<-entered
	must(t, conn.Close())
	time.Sleep(200 * time.Millisecond)
	close(release)

	_, err = client.CreateUplink(ctx, 0, 2)
	wantError(t, err, protocol.CodeNotFound, "network 0 does not exist")
}
