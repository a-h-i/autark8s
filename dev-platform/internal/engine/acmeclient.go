// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/acme"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// acmeReadyLimit bounds the wait for a started ACME service to answer, and acmeOrderLimit one order of a certificate.
const (
	acmeReadyLimit = 15 * time.Second
	acmeOrderLimit = 45 * time.Second
)

// ACMEServer is an ACME service as the engine reaches it: at its address, whatever its name resolves to.
type ACMEServer struct {
	At netip.AddrPort
	// Name is the name its endpoint's certificate is for, and its URLs are at.
	Name string
	// Root is the root its endpoint's certificate chains to, in DER.
	Root []byte
}

// ACMEOrder is what the engine asks an ACME service for: a certificate for names and a key, proven in a zone.
type ACMEOrder struct {
	Names []string
	Key   crypto.Signer
	Zone  dnsZone
}

// ACMEClient reaches a namespace's ACME service.
type ACMEClient interface {
	// Ready waits until the service answers with its directory, and fails when it does not in time.
	Ready(ctx context.Context, server ACMEServer) error
	// Obtain gets a certificate, and answers it with each CA above it but the root, in DER, one after the other.
	Obtain(ctx context.Context, server ACMEServer, order ACMEOrder) ([]byte, error)
}

// acmeHTTPS is an ACMEClient over golang.org/x/crypto/acme.
type acmeHTTPS struct{}

// directory is the URL of an ACME service's directory.
func (s ACMEServer) directory() string {
	return fmt.Sprintf("https://%s:%d/acme/", s.Name, s.At.Port()) + acmeProvisioner + "/directory"
}

// client is an HTTP client that connects to the server's address alone, trusts its root alone and uses no proxy.
func (s ACMEServer) client() (*http.Client, error) {
	root, err := x509.ParseCertificate(s.Root)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	roots.AddCert(root)
	dial := func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, s.At.String())
	}
	return &http.Client{Transport: &http.Transport{DialContext: dial, TLSClientConfig: &tls.Config{RootCAs: roots}, DisableKeepAlives: true}}, nil
}

func (acmeHTTPS) Ready(ctx context.Context, server ACMEServer) error {
	ctx, cancel := context.WithTimeout(ctx, acmeReadyLimit)
	defer cancel()
	client, err := server.client()
	if err != nil {
		return err
	}
	var last error
	for {
		_, err := (&acme.Client{DirectoryURL: server.directory(), HTTPClient: client}).Discover(ctx)
		if err == nil {
			return nil
		}
		if last == nil || ctx.Err() == nil {
			last = err
		}
		select {
		case <-ctx.Done():
			return fail(protocol.CodeInternal, "the ACME service did not answer on %s within %s: %v", server.At, acmeReadyLimit, last)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// Obtain orders with an account of its own, whose key is forgotten with the order.
func (acmeHTTPS) Obtain(ctx context.Context, server ACMEServer, order ACMEOrder) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, acmeOrderLimit)
	defer cancel()
	chain, err := obtain(ctx, server, order)
	if err != nil {
		return nil, fail(protocol.CodeInternal, "the ACME service on %s issued no certificate for %s: %v", server.At, strings.Join(order.Names, ", "), err)
	}
	return chain, nil
}

func obtain(ctx context.Context, server ACMEServer, wanted ACMEOrder) ([]byte, error) {
	httpClient, err := server.client()
	if err != nil {
		return nil, err
	}
	account, _, err := newKey()
	if err != nil {
		return nil, err
	}
	client := &acme.Client{DirectoryURL: server.directory(), Key: account, HTTPClient: httpClient}
	if _, err := client.Register(ctx, &acme.Account{}, acme.AcceptTOS); err != nil {
		return nil, err
	}
	order, err := client.AuthorizeOrder(ctx, acme.DomainIDs(wanted.Names...))
	if err != nil {
		return nil, err
	}
	for _, url := range order.AuthzURLs {
		if err := prove(ctx, client, url, wanted.Zone); err != nil {
			return nil, err
		}
	}
	if order, err = client.WaitOrder(ctx, order.URI); err != nil {
		return nil, err
	}
	request, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{DNSNames: wanted.Names}, wanted.Key)
	if err != nil {
		return nil, err
	}
	certificates, _, err := client.CreateOrderCert(ctx, order.FinalizeURL, request, true)
	return slices.Concat(certificates...), err
}

// prove answers a name's DNS-01 challenge in the zone, and takes the record out again however the challenge ends.
func prove(ctx context.Context, client *acme.Client, url string, zone dnsZone) (err error) {
	authorization, err := client.GetAuthorization(ctx, url)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(authorization.Challenges, func(c *acme.Challenge) bool { return c.Type == "dns-01" })
	if i < 0 {
		return errors.New("it offers no dns-01 challenge for " + authorization.Identifier.Value)
	}
	challenge := authorization.Challenges[i]
	value, err := client.DNS01ChallengeRecord(challenge.Token)
	if err != nil {
		return err
	}
	record := "_acme-challenge." + authorization.Identifier.Value
	defer func() { err = errors.Join(err, zone.removeTXT(context.WithoutCancel(ctx), record, value)) }()
	if err := zone.addTXT(ctx, record, value); err != nil {
		return err
	}
	if _, err := client.Accept(ctx, challenge); err != nil {
		return err
	}
	_, err = client.WaitAuthorization(ctx, url)
	return err
}
