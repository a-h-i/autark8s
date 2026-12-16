// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync"

	"golang.org/x/crypto/bcrypt"
)

// fakeZot is one running zot: it serves the certificate its files hold now, as zot does, unless it is stuck on the one
// it started with, and takes the user they held as it started.
type fakeZot struct {
	server *httptest.Server
	stuck  bool
	// listens is the address and port its configuration names.
	listens string
}

// fakeRegistry is every registry's zot, by unit.
type fakeRegistry struct {
	mu      sync.Mutex
	running map[string]*fakeZot
	starts  int
}

func (z *fakeRegistry) start(unit string, ct Container) error {
	z.stop(unit)
	var config struct {
		HTTP struct {
			Address, Port string
			TLS           struct{ Cert, Key string }
			Auth          struct{ Htpasswd struct{ Path string } }
		}
	}
	text, err := os.ReadFile(hostPath(ct, ct.Command[len(ct.Command)-1]))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(text, &config); err != nil {
		return err
	}
	users, err := os.ReadFile(hostPath(ct, config.HTTP.Auth.Htpasswd.Path))
	if err != nil {
		return err
	}
	name, hash, _ := strings.Cut(strings.TrimSpace(string(users)), ":")
	load := func() (tls.Certificate, error) {
		return tls.LoadX509KeyPair(hostPath(ct, config.HTTP.TLS.Cert), hostPath(ct, config.HTTP.TLS.Key))
	}
	first, err := load()
	if err != nil {
		return err
	}
	r := &fakeZot{listens: net.JoinHostPort(config.HTTP.Address, config.HTTP.Port)}
	r.server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		user, password, given := request.BasicAuth()
		if given && (user != name || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil) {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	r.server.TLS = &tls.Config{GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		z.mu.Lock()
		defer z.mu.Unlock()
		if r.stuck {
			return &tls.Config{Certificates: []tls.Certificate{first}}, nil
		}
		now, err := load()
		return &tls.Config{Certificates: []tls.Certificate{now}}, err
	}}
	r.server.StartTLS()
	z.mu.Lock()
	defer z.mu.Unlock()
	z.starts++
	z.running[unit] = r
	return nil
}

func (z *fakeRegistry) stop(unit string) {
	z.mu.Lock()
	r := z.running[unit]
	delete(z.running, unit)
	z.mu.Unlock()
	if r != nil {
		r.server.Close()
	}
}

func (z *fakeRegistry) stopAll() {
	z.mu.Lock()
	units := make([]string, 0, len(z.running))
	for unit := range z.running {
		units = append(units, unit)
	}
	z.mu.Unlock()
	for _, unit := range units {
		z.stop(unit)
	}
}

// unit is the running zot of a unit.
func (z *fakeRegistry) unit(unit string) *fakeZot {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.running[unit]
}

// dialRegistry connects to the zot of the namespace whose DNS service has an address, where zot's configuration has it listen.
func (c *fakeContainers) dialRegistry(ctx context.Context, network, address string) (net.Conn, error) {
	at := netip.MustParseAddrPort(address)
	c.mu.Lock()
	var to string
	for unit := range c.units {
		if r := c.zot.unit(unit); r != nil && r.listens == address && c.answering[netip.AddrPortFrom(at.Addr(), DNSPort)] == strings.Replace(unit, "-registry-", "-dns-", 1) {
			to = r.server.Listener.Addr().String()
		}
	}
	c.mu.Unlock()
	if to == "" {
		return nil, fmt.Errorf("connection refused: %s", address)
	}
	return (&net.Dialer{}).DialContext(ctx, network, to)
}
