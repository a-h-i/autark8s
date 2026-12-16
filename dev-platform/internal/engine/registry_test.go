// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"crypto/tls"
	"crypto/x509"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

const devRegistryUnit = "autark8s-dev-registry-dev.service"

func (w *world) startRegistry(namespace string) protocol.Service {
	w.t.Helper()
	s, err := w.client.StartService(ctxTests, namespace, protocol.ServiceRegistry)
	if err != nil {
		w.t.Fatalf("service start registry: %v", err)
	}
	return s
}

func (w *world) showRegistry(namespace string) protocol.Service {
	w.t.Helper()
	s, err := w.client.Service(ctxTests, namespace, protocol.ServiceRegistry)
	if err != nil {
		w.t.Fatalf("service show registry: %v", err)
	}
	return s
}

// registryServes is the chain dev's running registry sends.
func (w *world) registryServes() []*x509.Certificate {
	w.t.Helper()
	r := w.containers.zot.unit(devRegistryUnit)
	if r == nil {
		w.t.Fatal("no registry runs")
	}
	conn, err := tls.Dial("tcp", r.server.Listener.Addr().String(), &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		w.t.Fatal(err)
	}
	defer conn.Close()
	return conn.ConnectionState().PeerCertificates
}

func TestStartingTheRegistryMakesTheACMEServiceAndServesItsCertificateAtItsName(t *testing.T) {
	w := s3World(t)
	if _, err := w.client.Service(ctxTests, "dev", protocol.ServiceRegistry); code(err) != protocol.CodeNotFound || !strings.Contains(err.Error(), "service start registry --namespace dev") {
		t.Fatalf("show before a start: %v", err)
	}
	started := w.startRegistry("dev")
	if started.State != protocol.ServiceRunning || started.Address != "198.51.100.1:5000" || started.Endpoint != "https://registry."+devSuffix+":5000" {
		t.Errorf("started %+v", started)
	}
	if !slices.Equal(started.Made, []protocol.ServiceKind{protocol.ServiceACME}) || !w.containers.running(devACMEUnit) {
		t.Errorf("the start says it made %v, and the ACME service runs: %t", started.Made, w.containers.running(devACMEUnit))
	}
	chain := w.registryServes()
	if len(chain) != 3 || !slices.Equal(chain[0].DNSNames, []string{"registry." + devSuffix}) || len(chain[0].IPAddresses) != 0 {
		t.Errorf("it serves %d certificates, the first for %v and %v", len(chain), chain[0].DNSNames, chain[0].IPAddresses)
	}
	if started.CertificateEnds == nil || !started.CertificateEnds.Equal(chain[0].NotAfter) {
		t.Errorf("its certificate ends %v, and it says %v", chain[0].NotAfter, started.CertificateEnds)
	}
	if at := w.containers.s3.point("registry." + devSuffix); at != netip.MustParseAddr("198.51.100.1") {
		t.Errorf("its name is at %v", at)
	}
	if network := w.ownNetwork(devRegistryUnit); network == nil || !slices.Equal(network.TCP, []netip.AddrPort{netip.MustParseAddrPort("198.51.100.1:5000")}) || len(network.UDP) != 0 {
		t.Errorf("the workstation reaches it at %+v", network)
	}
	if again := w.startRegistry("dev"); len(again.Made) != 0 || w.containers.zot.starts != 1 {
		t.Errorf("started again it says it made %v, after %d starts of its container", again.Made, w.containers.zot.starts)
	}
}

func TestARunningRegistryServesANewCertificateWithoutARestart(t *testing.T) {
	w := s3World(t)
	w.startRegistry("dev")
	first := w.registryServes()[0]
	w.engine.now = func() time.Time { return first.NotAfter.Add(-certificateRenewal + time.Hour) }
	started := w.startRegistry("dev")
	second := w.registryServes()[0]
	if second.Equal(first) || started.CertificateEnds == nil || !started.CertificateEnds.Equal(second.NotAfter) {
		t.Errorf("it serves a certificate until %v, and says %v", second.NotAfter, started.CertificateEnds)
	}
	if w.containers.zot.starts != 1 {
		t.Errorf("the new certificate took %d starts", w.containers.zot.starts)
	}
}

func TestARegistryThatKeepsItsOldCertificateIsStartedAgain(t *testing.T) {
	w := s3World(t)
	w.startRegistry("dev")
	first := w.registryServes()[0]
	w.containers.zot.mu.Lock()
	w.containers.zot.running[devRegistryUnit].stuck = true
	w.containers.zot.mu.Unlock()
	w.engine.now = func() time.Time { return first.NotAfter.Add(-certificateRenewal + time.Hour) }
	if w.startRegistry("dev"); w.registryServes()[0].Equal(first) || w.containers.zot.starts != 2 {
		t.Errorf("it serves its old certificate: %t, after %d starts", w.registryServes()[0].Equal(first), w.containers.zot.starts)
	}
}

func TestTheRegistrysCredentialAndFilesOutlastARestartAndGoWithTheService(t *testing.T) {
	w := s3World(t)
	w.startRegistry("dev")
	shown := w.showRegistry("dev")
	credential, held := *shown.Credential, filepath.Join(shown.Files, "data", "held")
	if credential.User == "" || len(credential.Password) < 20 {
		t.Fatalf("the credential %+v", credential)
	}
	if err := os.WriteFile(held, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	same := func(when string) {
		t.Helper()
		if now := *w.showRegistry("dev").Credential; now != credential {
			t.Errorf("%s the credential is another", when)
		}
		if _, err := os.Stat(held); err != nil || !w.containers.running(devRegistryUnit) {
			t.Errorf("%s what it held: %v, and it runs: %t", when, err, w.containers.running(devRegistryUnit))
		}
	}
	w.stopService(protocol.ServiceRegistry)
	w.startRegistry("dev")
	same("after a stop and a start")
	w.netd.reboot()
	w.containers.reboot()
	if _, err := w.client.MakeNetwork(ctxTests, "dev"); err != nil {
		t.Fatal(err)
	}
	same("after a restart of the workstation")
	if err := w.client.RemoveService(ctxTests, "dev", protocol.ServiceRegistry); err != nil {
		t.Fatal(err)
	}
	if at := w.containers.s3.point("registry." + devSuffix); at.IsValid() || w.containers.running(devRegistryUnit) {
		t.Errorf("after its removal its name is at %v, and it runs: %t", at, w.containers.running(devRegistryUnit))
	}
	w.startRegistry("dev")
	if _, err := os.Stat(held); err == nil || w.showRegistry("dev").Credential.Password == credential.Password {
		t.Errorf("a registry made again has the removed one's password, or what it held: %v", err)
	}
}

func TestTheRegistrysPasswordIsShownOnlyByShow(t *testing.T) {
	w := s3World(t)
	w.startRegistry("dev")
	password := w.showRegistry("dev").Credential.Password
	if !strings.Contains(w.rawGet(protocol.ServicePath("dev", protocol.ServiceRegistry)), password) {
		t.Fatal("show does not carry the password")
	}
	w.containers.mu.Lock()
	ct := w.containers.units[devRegistryUnit].container
	w.containers.mu.Unlock()
	texts := map[string]string{"the list": w.rawGet(protocol.ServicesPath), "the container's command and environment": strings.Join(append(ct.Command, ct.Env...), " ")}
	for _, name := range []string{"config.json", "htpasswd"} {
		text, err := os.ReadFile(filepath.Join(ct.Mounts[0].Host, name))
		if err != nil {
			t.Fatal(err)
		}
		texts[name] = string(text)
	}
	w.stopService(protocol.ServiceRegistry)
	w.containers.taken[netip.MustParseAddrPort("198.51.100.1:5000")] = true
	_, failure := w.client.StartService(ctxTests, "dev", protocol.ServiceRegistry)
	if code(failure) != protocol.CodeConflict {
		t.Fatalf("a start on a taken port: %v", failure)
	}
	texts["a failure"] = failure.Error()
	for what, text := range texts {
		if strings.Contains(text, password) {
			t.Errorf("%s carries the password: %s", what, text)
		}
	}
}

func TestARunningRegistryWhoseUserFileIsAnotherTakesTheCredentialAgain(t *testing.T) {
	w := s3World(t)
	w.startRegistry("dev")
	users := filepath.Join(w.showRegistry("dev").Files, "etc", "htpasswd")
	if err := os.WriteFile(users, []byte("someone:$2a$10$else\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s := w.startRegistry("dev"); s.State != protocol.ServiceRunning || w.containers.zot.starts != 2 {
		t.Errorf("it is %s after %d starts", s.State, w.containers.zot.starts)
	}
}

func TestOnlyAContainerThatCallsOutLooksNamesUpAtTheWorkstation(t *testing.T) {
	for outward, resolver := range map[bool]string{false: "--dns=127.0.0.1", true: "--dns=" + ownResolver} {
		options := networkOptions(Container{Network: &OwnNetwork{Outward: outward}})
		if !slices.Contains(options, resolver) {
			t.Errorf("outward %t: %v", outward, options)
		}
	}
}
