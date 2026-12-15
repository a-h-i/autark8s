// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package engine

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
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

// acmeOf reaches the ACME services that run in the fake's containers.
type acmeOf struct{ containers *fakeContainers }

// running is the container of the ACME service that runs on an address.
func (a acmeOf) running(at netip.AddrPort) (Container, bool) {
	for _, u := range a.containers.units {
		if u.container.Network != nil && u.container.Network.Publish == at && u.state != protocol.ServiceFailed {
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
	if !ok || a.containers.answering[ct.Network.DNS] != dns {
		return nil, fmt.Errorf("the ACME service's lookups do not reach the DNS service the record is in")
	}
	conf := a.containers.units[dns].container.Mounts[0].Host
	if key, err := os.ReadFile(filepath.Join(conf, "key.conf")); err != nil || !slices.Contains(quoted(string(key)), order.Zone.Secret) {
		return nil, fmt.Errorf("the update's key is not the DNS service's")
	}
	a.containers.acme.orders++
	chain, key, lifetime, err := stepFiles(ct)
	if err != nil {
		return nil, err
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), DNSNames: order.Names, NotBefore: time.Now().Add(-time.Minute),
		NotAfter: time.Now().Add(lifetime), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, leaf, chain[0], order.Key.Public(), key)
	for _, ca := range chain {
		der = append(der, ca.Raw...)
	}
	return der, err
}
