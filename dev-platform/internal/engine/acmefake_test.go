// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package engine

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"text/template"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// fakeACME is every ACME service's step-ca: it issues with the CA its files hold, for as long as they say.
type fakeACME struct {
	// refuse: the answer to every order, and silent: no started service answers.
	refuse error
	silent bool
	// orders counts the certificates ordered, and starts the containers started.
	orders, starts int
}

// start reads what step-ca reads as it starts, and fails as it does when a file is missing or a pair does not match.
func (a *fakeACME) start(ct Container) error {
	a.starts++
	_, _, _, err := stepFiles(ct)
	return err
}

// stepFiles reads an ACME service's CA chain, its key, and how long its certificates last.
func stepFiles(ct Container) ([]*x509.Certificate, *ecdsa.PrivateKey, time.Duration, error) {
	etc := ct.Mounts[0].Host
	var config struct {
		Authority struct {
			Provisioners []struct {
				Claims struct {
					Default string `json:"defaultTLSCertDuration"`
				} `json:"claims"`
			} `json:"provisioners"`
		} `json:"authority"`
	}
	text, err := os.ReadFile(filepath.Join(etc, "ca.json"))
	if err == nil {
		err = json.Unmarshal(text, &config)
	}
	if err != nil {
		return nil, nil, 0, err
	}
	lifetime, err := time.ParseDuration(config.Authority.Provisioners[0].Claims.Default)
	if err != nil {
		return nil, nil, 0, err
	}
	text, err = os.ReadFile(filepath.Join(etc, "ca.pem"))
	if err != nil {
		return nil, nil, 0, err
	}
	var chain []*x509.Certificate
	for block, rest := pem.Decode(text); block != nil; block, rest = pem.Decode(rest) {
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, nil, 0, err
		}
		chain = append(chain, cert)
	}
	text, err = os.ReadFile(filepath.Join(etc, "ca-key.pem"))
	if err != nil {
		return nil, nil, 0, err
	}
	block, _ := pem.Decode(text)
	key, err := parseKey(block.Bytes)
	if err != nil {
		return nil, nil, 0, err
	}
	if !key.PublicKey.Equal(chain[0].PublicKey) {
		return nil, nil, 0, fmt.Errorf("the key is not the first certificate's")
	}
	return chain, key, lifetime, nil
}

// stepNames fails as step-ca does when the limit of its CA does not allow a name, or its template makes no certificate.
func stepNames(ct Container, names []string) error {
	var config struct {
		Authority struct {
			Provisioners []struct {
				Options struct{ X509 struct{ Template string } }
			}
		}
	}
	text, err := os.ReadFile(filepath.Join(ct.Mounts[0].Host, "ca.json"))
	if err == nil {
		err = json.Unmarshal(text, &config)
	}
	if err != nil {
		return err
	}
	made, err := template.New("").Funcs(template.FuncMap{
		"toJson": func(v any) (string, error) { text, err := json.Marshal(v); return string(text), err },
	}).Parse(config.Authority.Provisioners[0].Options.X509.Template)
	if err != nil {
		return err
	}
	type san struct{ Type, Value string }
	var sans []san
	for _, name := range names {
		kind := "dns"
		if net.ParseIP(name) != nil {
			kind = "ip"
		}
		sans = append(sans, san{kind, name})
	}
	var certificate bytes.Buffer
	if err := made.Execute(&certificate, map[string]any{"Subject": map[string]string{}, "SANs": sans}); err != nil {
		return err
	}
	if !json.Valid(certificate.Bytes()) {
		return fmt.Errorf("the template makes no certificate: %s", certificate.String())
	}
	_, err = stepSign(ct, names, nil)
	return err
}

// stepSign signs a certificate for names and a key, a new one when it is nil, with an ACME service's CA, and answers it
// with the chain above it once it holds under the engine's CA.
func stepSign(ct Container, names []string, key crypto.PublicKey) ([]byte, error) {
	chain, caKey, lifetime, err := stepFiles(ct)
	if err != nil {
		return nil, err
	}
	if key == nil {
		made, _, err := newKey()
		if err != nil {
			return nil, err
		}
		key = &made.PublicKey
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), NotBefore: time.Now().Add(-time.Minute),
		NotAfter: time.Now().Add(lifetime), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	for _, name := range names {
		if ip := net.ParseIP(name); ip != nil {
			leaf.IPAddresses = append(leaf.IPAddresses, ip)
		} else {
			leaf.DNSNames = append(leaf.DNSNames, name)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, chain[0], key, caKey)
	if err != nil {
		return nil, err
	}
	if leaf, err = x509.ParseCertificate(der); err != nil {
		return nil, err
	}
	above, between := x509.NewCertPool(), x509.NewCertPool()
	above.AddCert(chain[1])
	between.AddCert(chain[0])
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: above, Intermediates: between}); err != nil {
		return nil, err
	}
	return slices.Concat(der, chain[0].Raw, chain[1].Raw), nil
}

// acmeOf reaches the ACME services that run in the fake's containers.
type acmeOf struct{ containers *fakeContainers }

// running is the container of the ACME service that an address of the workstation reaches, through the network it joins.
func (a acmeOf) running(at netip.AddrPort) (Container, bool) {
	for _, u := range a.containers.units {
		dns := a.containers.units[u.container.Joins]
		if dns != nil && (dns.container.Network == nil || slices.Contains(dns.container.Network.TCP, at)) && u.state != protocol.ServiceFailed {
			u.state = protocol.ServiceRunning
			return u.container, !a.containers.acme.silent
		}
	}
	return Container{}, false
}

func (a acmeOf) Ready(_ context.Context, server ACMEServer) error {
	a.containers.mu.Lock()
	defer a.containers.mu.Unlock()
	if _, ok := a.running(server.At); !ok {
		return &protocol.Error{Code: protocol.CodeInternal, Message: fmt.Sprintf("the ACME service did not answer on %s", server.At)}
	}
	return nil
}

// lookupsReach says whether a DNS service's records answer step-ca's lookups: on a network of their own when both are on
// it, and on the workstation's through its resolver, unless step-ca is told of another.
func (a acmeOf) lookupsReach(ct Container, dns string) bool {
	joined := a.containers.units[ct.Joins].container
	pinned := slices.Contains(ct.Command, "--resolver=127.0.0.1:53")
	if joined.Network == nil {
		return !pinned
	}
	return ct.Joins == dns && a.containers.inside[dns]
}

func (a acmeOf) Obtain(_ context.Context, server ACMEServer, order ACMEOrder) ([]byte, error) {
	a.containers.mu.Lock()
	defer a.containers.mu.Unlock()
	ct, ok := a.running(server.At)
	if !ok {
		return nil, fmt.Errorf("no ACME service on %s", server.At)
	}
	if a.containers.acme.refuse != nil {
		return nil, a.containers.acme.refuse
	}
	dns, ok := a.containers.answering[order.Zone.At]
	if !ok || !a.lookupsReach(ct, dns) {
		return nil, fmt.Errorf("the ACME service's lookups do not reach the DNS service the record is in")
	}
	conf := a.containers.units[dns].container.Mounts[0].Host
	if key, err := os.ReadFile(filepath.Join(conf, "key.conf")); err != nil || !slices.Contains(quoted(string(key)), order.Zone.Secret) {
		return nil, fmt.Errorf("the update's key is not the DNS service's")
	}
	if err := stepNames(ct, order.Names); err != nil {
		return nil, err
	}
	a.containers.acme.orders++
	return stepSign(ct, order.Names, order.Key.Public())
}
