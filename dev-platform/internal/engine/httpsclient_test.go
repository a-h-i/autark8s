// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestTheHTTPSClientStaysAtItsAddress(t *testing.T) {
	// httptest's certificate is its own root, for example.com.
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	defer server.Close()
	var dialed []string
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		dialed = append(dialed, address)
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}
	at := netip.MustParseAddrPort(server.Listener.Addr().String())
	client, err := httpsClient(dial, at, server.Certificate().Raw)
	if err != nil {
		t.Fatal(err)
	}
	answer, err := client.Get("https://example.com/")
	if err != nil {
		t.Fatal(err)
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusFound {
		t.Errorf("a redirect answered %s", answer.Status)
	}
	if len(dialed) != 1 || dialed[0] != at.String() {
		t.Errorf("it connected to %v, and the service is at %s", dialed, at)
	}
}
