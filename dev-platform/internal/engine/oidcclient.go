// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// oidcReadyLimit bounds the wait for a started OIDC service to answer, and oidcRequestLimit one request to it.
const (
	oidcReadyLimit   = 45 * time.Second
	oidcRequestLimit = 5 * time.Second
)

// maxOIDCAnswer bounds an answer of an OIDC service the engine reads.
const maxOIDCAnswer = 64 << 10

// OIDCServer is an OIDC service as the engine reaches it: its address, its name, and the root its certificate chains to.
type OIDCServer struct {
	At   netip.AddrPort
	Name string
	// Root is the root's certificate in DER.
	Root []byte
}

// OIDCClient asks an OIDC service for the key its issuer signs with.
type OIDCClient struct {
	// Dial connects to a service's address.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
}

// Ready waits until the service's issuer signs with a key, and fails when it signs with another or does not answer in
// time. The mock server gives its one configured key to the first issuer path that is asked for.
func (c OIDCClient) Ready(ctx context.Context, server OIDCServer, want *rsa.PublicKey) error {
	ctx, cancel := context.WithTimeout(ctx, oidcReadyLimit)
	defer cancel()
	var last error
	for {
		key, err := c.signingKey(ctx, server)
		switch {
		case err == nil && key.Equal(want):
			return nil
		case err == nil:
			return fail(protocol.CodeInternal, "the OIDC service on %s signs with a key that is not the engine's: a request for another issuer came before the engine's. Start it again", server.At)
		}
		if last == nil || ctx.Err() == nil {
			last = err
		}
		select {
		case <-ctx.Done():
			return fail(protocol.CodeInternal, "the OIDC service did not answer on %s within %s: %v", server.At, oidcReadyLimit, last)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// signingKey reads the one key of the issuer's JSON Web Key set.
func (c OIDCClient) signingKey(ctx context.Context, server OIDCServer) (*rsa.PublicKey, error) {
	root, err := x509.ParseCertificate(server.Root)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	roots.AddCert(root)
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return c.Dial(ctx, network, server.At.String())
		},
		TLSClientConfig:   &tls.Config{RootCAs: roots, ServerName: server.Name, MinVersion: tls.VersionTLS12},
		DisableKeepAlives: true,
	}
	ctx, cancel := context.WithTimeout(ctx, oidcRequestLimit)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("https://%s:%d/%s/jwks", server.Name, server.At.Port(), oidcIssuer), nil)
	if err != nil {
		return nil, err
	}
	response, err := transport.RoundTrip(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("its key set answered %s", response.Status)
	}
	var set struct {
		Keys []struct{ N, E string }
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxOIDCAnswer)).Decode(&set); err != nil {
		return nil, err
	}
	if len(set.Keys) != 1 {
		return nil, fmt.Errorf("its key set holds %d keys", len(set.Keys))
	}
	n, err := base64.RawURLEncoding.DecodeString(set.Keys[0].N)
	if err != nil {
		return nil, err
	}
	e, err := base64.RawURLEncoding.DecodeString(set.Keys[0].E)
	if err != nil {
		return nil, err
	}
	return &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}, nil
}
