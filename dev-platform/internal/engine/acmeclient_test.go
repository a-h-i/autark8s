// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package engine

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/acme"
)

// testCA is a CA with no limit, since a stand-in listens on the loopback address, which the rule's CAs sign for no one.
type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

// sign signs a certificate, self-signed when the CA has none yet, and answers it in DER.
func (ca testCA) sign(t *testing.T, template *x509.Certificate, key crypto.PublicKey) []byte {
	t.Helper()
	template.SerialNumber = big.NewInt(time.Now().UnixNano())
	template.NotBefore, template.NotAfter = time.Now().Add(-time.Minute), time.Now().Add(time.Hour)
	parent := ca.cert
	if parent == nil {
		parent = template
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, key, ca.key)
	if err != nil {
		t.Error(err)
	}
	return der
}

func newTestCA(t *testing.T) testCA {
	t.Helper()
	key, _, err := newKey()
	if err != nil {
		t.Fatal(err)
	}
	ca := testCA{key: key}
	cert, err := x509.ParseCertificate(ca.sign(t, &x509.Certificate{IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}, &key.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	ca.cert = cert
	return ca
}

// acmeStandIn is an ACME server of one order at a time, which holds a name valid once its TXT record holds the answer
// to the challenge, and no other value.
type acmeStandIn struct {
	t      *testing.T
	server ACMEServer
	ca     testCA
	zone   *updatedZone
	// offers is the one type of challenge it offers.
	offers string

	mu         sync.Mutex
	thumbprint string
	names      []string
	valid      map[int]bool
	issued     []byte
}

func newACMEStandIn(t *testing.T, zone *updatedZone) *acmeStandIn {
	t.Helper()
	s := &acmeStandIn{t: t, ca: newTestCA(t), zone: zone, offers: "dns-01", valid: map[int]bool{}}
	key, _, err := newKey()
	if err != nil {
		t.Fatal(err)
	}
	own := s.ca.sign(t, &x509.Certificate{IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}}, &key.PublicKey)
	server := httptest.NewUnstartedServer(http.HandlerFunc(s.serve))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{own}, PrivateKey: key}}}
	server.StartTLS()
	t.Cleanup(server.Close)
	s.server = ACMEServer{At: netip.MustParseAddrPort(server.Listener.Addr().String()), Root: s.ca.cert.Raw}
	return s
}

func (s *acmeStandIn) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	url := func(path string) string { return "https://" + r.Host + path }
	answer := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	w.Header().Set("Replay-Nonce", rand.Text())
	var signed struct{ Protected, Payload string }
	_ = json.NewDecoder(r.Body).Decode(&signed)
	protected, _ := base64.RawURLEncoding.DecodeString(signed.Protected)
	payload, _ := base64.RawURLEncoding.DecodeString(signed.Payload)
	kind, number, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	i, _ := strconv.Atoi(number)
	switch kind {
	case "acme":
		answer(http.StatusOK, map[string]string{"newNonce": url("/nonce"), "newAccount": url("/account"), "newOrder": url("/order")})
	case "nonce":
	case "account":
		var header struct{ JWK struct{ X, Y string } }
		_ = json.Unmarshal(protected, &header)
		x, _ := base64.RawURLEncoding.DecodeString(header.JWK.X)
		y, _ := base64.RawURLEncoding.DecodeString(header.JWK.Y)
		key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), slices.Concat([]byte{4}, x, y))
		if err != nil {
			s.t.Errorf("the account's key: %v", err)
			return
		}
		s.thumbprint, _ = acme.JWKThumbprint(key)
		w.Header().Set("Location", url("/account/1"))
		answer(http.StatusCreated, map[string]string{"status": "valid"})
	case "order":
		if number == "" {
			var order struct{ Identifiers []struct{ Value string } }
			_ = json.Unmarshal(payload, &order)
			s.names = nil
			for _, id := range order.Identifiers {
				s.names = append(s.names, id.Value)
			}
		}
		var proofs []string
		for i := range s.names {
			proofs = append(proofs, url(fmt.Sprintf("/authz/%d", i)))
		}
		status := "pending"
		if len(s.valid) == len(s.names) {
			status = "ready"
		}
		w.Header().Set("Location", url("/order/1"))
		answer(map[bool]int{true: http.StatusCreated, false: http.StatusOK}[number == ""],
			map[string]any{"status": status, "authorizations": proofs, "finalize": url("/finalize")})
	case "authz":
		status := map[bool]string{true: "valid", false: "pending"}[s.valid[i]]
		answer(http.StatusOK, map[string]any{"status": status, "identifier": map[string]string{"type": "dns", "value": strings.TrimPrefix(s.names[i], "*.")},
			"challenges": []any{map[string]string{"type": s.offers, "url": url(fmt.Sprintf("/challenge/%d", i)), "token": "token-" + number, "status": status}}})
	case "challenge":
		want := sha256.Sum256([]byte("token-" + number + "." + s.thumbprint))
		held := s.zone.values("_acme-challenge." + strings.TrimPrefix(s.names[i], "*."))
		if !slices.Equal(held, []string{base64.RawURLEncoding.EncodeToString(want[:])}) {
			answer(http.StatusForbidden, map[string]string{"type": "urn:ietf:params:acme:error:incorrectResponse", "detail": fmt.Sprintf("the name holds %v", held)})
			return
		}
		s.valid[i] = true
		answer(http.StatusOK, map[string]string{"type": "dns-01", "status": "valid"})
	case "finalize":
		var asked struct{ CSR string }
		_ = json.Unmarshal(payload, &asked)
		der, _ := base64.RawURLEncoding.DecodeString(asked.CSR)
		request, err := x509.ParseCertificateRequest(der)
		if err != nil {
			s.t.Errorf("the request: %v", err)
			return
		}
		s.issued = s.ca.sign(s.t, &x509.Certificate{DNSNames: request.DNSNames}, request.PublicKey)
		w.Header().Set("Location", url("/order/1"))
		answer(http.StatusOK, map[string]any{"status": "valid", "certificate": url("/certificate")})
	case "certificate":
		w.Header().Set("Content-Type", "application/pem-certificate-chain")
		for _, der := range [][]byte{s.issued, s.ca.cert.Raw} {
			_ = pem.Encode(w, &pem.Block{Type: "CERTIFICATE", Bytes: der})
		}
	}
}

func TestTheEnginesClientProvesEachNameInTheZoneAndAnswersTheChain(t *testing.T) {
	zone := newUpdatedZone(t, "dev.internal")
	server := newACMEStandIn(t, zone)
	ctx := context.Background()
	if err := (acmeHTTPS{}).Ready(ctx, server.server); err != nil {
		t.Fatal(err)
	}
	key, pkcs8, err := newKey()
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"s3.dev.internal", "*.s3.dev.internal"}
	chain, err := acmeHTTPS{}.Obtain(ctx, server.server, ACMEOrder{Names: names, Key: key, Zone: zone.dnsZone})
	if err != nil {
		t.Fatal(err)
	}
	if err := checkCertificate(certificateRecord{Key: pkcs8, Chain: chain}, server.server.Root, names, time.Now()); err != nil {
		t.Error(err)
	}
	if certificates, err := x509.ParseCertificates(chain); err != nil || len(certificates) != 2 {
		t.Errorf("the chain holds %d certificates, %v", len(certificates), err)
	}
	if left := zone.values("_acme-challenge.s3.dev.internal"); len(left) != 0 {
		t.Errorf("the challenges' records are left: %v", left)
	}
}

func TestAnOrderThatFailsSaysWhyAndLeavesNoRecord(t *testing.T) {
	zone := newUpdatedZone(t, "dev.internal")
	server := newACMEStandIn(t, zone)
	key, _, err := newKey()
	if err != nil {
		t.Fatal(err)
	}
	const record = "_acme-challenge.s3.dev.internal"
	obtain := func() error {
		_, err := acmeHTTPS{}.Obtain(context.Background(), server.server, ACMEOrder{Names: []string{"s3.dev.internal"}, Key: key, Zone: zone.dnsZone})
		return err
	}
	if err := zone.addTXT(context.Background(), record, "stale"); err != nil {
		t.Fatal(err)
	}
	if err := obtain(); err == nil || !strings.Contains(err.Error(), "s3.dev.internal") || !strings.Contains(err.Error(), "incorrectResponse") {
		t.Errorf("a refused challenge: %v", err)
	}
	if left := zone.values(record); !slices.Equal(left, []string{"stale"}) {
		t.Errorf("the name holds %v after a refused challenge", left)
	}
	server.mu.Lock()
	server.offers = "http-01"
	server.mu.Unlock()
	if err := obtain(); err == nil || !strings.Contains(err.Error(), "no dns-01 challenge for s3.dev.internal") {
		t.Errorf("a server without dns-01: %v", err)
	}
}

func TestAnACMEServerUnderAnotherRootIsNotReady(t *testing.T) {
	server := newACMEStandIn(t, newUpdatedZone(t, "dev.internal")).server
	server.Root = newTestCA(t).cert.Raw
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := (acmeHTTPS{}).Ready(ctx, server); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("answered %v", err)
	}
}
