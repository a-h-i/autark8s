// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package netd

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// serve runs the daemon's server on a socket of the test's own and returns the socket and the channel Serve ends on.
func serve(t *testing.T, sys System, idle time.Duration) (string, <-chan error) {
	t.Helper()
	socket := filepath.Join(t.TempDir(), "net.sock")
	listener, err := net.Listen("unix", socket)
	must(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- Serve(ctx, listener, NewHandler(NewManager(sys)), idle) }()
	t.Cleanup(cancel)
	return socket, ended
}

func TestTheSixRequestsOverTheSocket(t *testing.T) {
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

func TestTheServerTakesNothingButTheSixRequests(t *testing.T) {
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
		{name: "removing an uplink", method: "DELETE", path: "/v1/networks/0/uplinks/1", status: http.StatusMethodNotAllowed},
		{name: "another version", method: "PUT", path: "/v2/networks/0", body: `{}`, status: http.StatusNotFound},
		{name: "a path beside the six", method: "PUT", path: "/v1/commands", body: `{}`, status: http.StatusNotFound},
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
