// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package engine

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

const (
	devACMEUnit = "autark8s-dev-acme-dev.service"
	devDNSUnit  = "autark8s-dev-dns-dev.service"
)

var devACME = netip.MustParseAddrPort("198.51.100.1:8443")

// ownNetwork is the network of its own a namespace's running DNS service is on, if any.
func (w *world) ownNetwork(unit string) *OwnNetwork {
	w.containers.mu.Lock()
	defer w.containers.mu.Unlock()
	if u, ok := w.containers.units[unit]; ok {
		return u.container.Network
	}
	return nil
}

// refusesNames fails the test unless a namespace's ACME service itself refuses each name, whoever proved it.
func (w *world) refusesNames(namespace string, names ...string) {
	w.t.Helper()
	w.containers.mu.Lock()
	defer w.containers.mu.Unlock()
	ct := w.containers.units[serviceUnit(namespace, protocol.ServiceACME)].container
	for _, name := range names {
		if err := stepNames(ct, []string{name}); err == nil || !strings.Contains(err.Error(), "in no zone of the namespace") {
			w.t.Errorf("the ACME service of %s does not refuse %s: %v", namespace, name, err)
		}
	}
}

var quotedText = regexp.MustCompile(`"([^"]*)"`)

// quoted are the quoted strings of a BIND configuration.
func quoted(conf string) []string {
	var out []string
	for _, match := range quotedText.FindAllStringSubmatch(conf, -1) {
		out = append(out, match[1])
	}
	return out
}

func (w *world) startACME(namespace string) protocol.Service {
	w.t.Helper()
	s, err := w.client.StartService(ctxTests, namespace, protocol.ServiceACME)
	if err != nil {
		w.t.Fatalf("service start acme: %v", err)
	}
	return s
}

func (w *world) showACME(namespace string) protocol.Service {
	w.t.Helper()
	s, err := w.client.Service(ctxTests, namespace, protocol.ServiceACME)
	if err != nil {
		w.t.Fatalf("service show acme: %v", err)
	}
	return s
}

// acmeCAs are the certificates an ACME service's files hold: its own CA's, then the engine's.
func (w *world) acmeCAs(namespace string) []*x509.Certificate {
	w.t.Helper()
	text, err := os.ReadFile(filepath.Join(w.engine.services.folder(namespace, protocol.ServiceACME), "etc", "ca.pem"))
	if err != nil {
		w.t.Fatal(err)
	}
	var out []*x509.Certificate
	for block, rest := pem.Decode(text); block != nil; block, rest = pem.Decode(rest) {
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			w.t.Fatal(err)
		}
		out = append(out, cert)
	}
	return out
}

// certify asks for a certificate as a service's start does, with the lock held.
func (w *world) certify(namespace string, names ...string) (certificateRecord, error) {
	w.t.Helper()
	w.engine.mu.Lock()
	defer w.engine.mu.Unlock()
	ns, err := w.engine.recorded(ctxTests, namespace)
	if err != nil {
		w.t.Fatal(err)
	}
	return w.engine.certificate(ctxTests, ns, protocol.ServiceGit, names)
}

func (w *world) mustCertify(namespace string, names ...string) certificateRecord {
	w.t.Helper()
	rec, err := w.certify(namespace, names...)
	if err != nil {
		w.t.Fatalf("a certificate for %v: %v", names, err)
	}
	return rec
}

// certifiedWorld is a world with namespace dev, its zone dev.internal, its ACME service, and a Git service to certify.
func certifiedWorld(t *testing.T) *world {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.mustZone("dev", "dev.internal")
	w.startGit("dev")
	w.startACME("dev")
	return w
}

func TestANamespaceHasNoACMEServiceUntilOneIsStarted(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	if _, err := w.client.Service(ctxTests, "dev", protocol.ServiceACME); code(err) != protocol.CodeNotFound || !strings.Contains(err.Error(), "service start acme --namespace dev") {
		t.Fatalf("show before a start: %v", err)
	}
	if w.ownNetwork(devDNSUnit) != nil || strings.Contains(w.containers.lastChecked(), "127.0.0.1") {
		t.Error("the DNS service takes an ACME service's lookups in a namespace that has none")
	}
	started := w.startACME("dev")
	if started.State != protocol.ServiceRunning || started.Address != "198.51.100.1:8443" || started.Directory != "https://198.51.100.1:8443/acme/acme/directory" {
		t.Errorf("started: %+v", started)
	}
	if ca := w.showCA(); started.Root != ca.Certificate {
		t.Errorf("the service shows the root %q, and ca show %q", started.Root, ca.Certificate)
	}
	if !w.containers.listening(devDNS) {
		t.Error("the DNS service does not take its own queries beside the ACME service's lookups")
	}
	if own := w.ownNetwork(devDNSUnit); own == nil || slices.ContainsFunc(slices.Concat(own.TCP, own.UDP), func(at netip.AddrPort) bool { return at != devDNS && at != devACME }) {
		t.Errorf("the workstation reaches more of the two services' network than their own ports: %+v", own)
	}
	if !strings.Contains(w.containers.lastChecked(), "allow-recursion { 198.51.100.0/24; };") {
		t.Errorf("the ACME service's lookups may leave the namespace's zones:\n%s", w.containers.lastChecked())
	}
	if err := w.client.RemoveService(ctxTests, "dev", protocol.ServiceACME); err != nil {
		t.Fatal(err)
	}
	if w.containers.running(devACMEUnit) || w.ownNetwork(devDNSUnit) != nil || !w.containers.listening(devDNS) {
		t.Error("the removed service runs, or the DNS service did not go back to the workstation's network")
	}
	if _, err := os.Stat(started.Files); !os.IsNotExist(err) {
		t.Errorf("the removed service's files: %v", err)
	}
	if err := w.client.RemoveService(ctxTests, "dev", protocol.ServiceACME); err != nil {
		t.Errorf("a second removal: %v", err)
	}
}

func TestTheACMEServiceGetsACAOfItsOwnAndNeverTheEnginesKey(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.mustCreate("ops", "203.0.113.1/24")
	w.startACME("dev")
	w.startACME("ops")
	ca, _ := w.recordedCA()
	dev, ops := w.acmeCAs("dev"), w.acmeCAs("ops")
	if len(dev) != 2 || !bytes.Equal(dev[1].Raw, ca.Intermediate) || dev[0].CheckSignatureFrom(dev[1]) != nil {
		t.Fatalf("ca.pem does not hold the service's CA, then the engine's: %d certificates", len(dev))
	}
	if bytes.Equal(dev[0].RawSubjectPublicKeyInfo, ops[0].RawSubjectPublicKeyInfo) || bytes.Equal(dev[0].RawSubjectPublicKeyInfo, dev[1].RawSubjectPublicKeyInfo) {
		t.Error("two CAs share a key")
	}
	engineKey := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: ca.Key}))
	err := filepath.Walk(w.services.Dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		text, err := os.ReadFile(path)
		if strings.Contains(string(text), engineKey) {
			t.Errorf("%s holds the engine's key", path)
		}
		if info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s is open to others: %v", path, info.Mode())
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTheACMEServiceKeepsItsCAAcrossRestarts(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	accounts := filepath.Join(w.startACME("dev").Files, "data", "accounts")
	if err := os.WriteFile(accounts, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	first := w.acmeCAs("dev")[0]
	same := func(when string) {
		t.Helper()
		if !w.containers.running(devACMEUnit) || !first.Equal(w.acmeCAs("dev")[0]) {
			t.Errorf("%s the service does not run with the same CA", when)
		}
		if text, err := os.ReadFile(accounts); err != nil || string(text) != "kept" {
			t.Errorf("%s the accounts: %q, %v", when, text, err)
		}
	}
	starts := w.containers.acme.starts
	w.startACME("dev")
	same("started while it runs,")
	if w.containers.acme.starts != starts {
		t.Error("a start of a running service restarted it")
	}
	if _, err := w.client.StopService(ctxTests, "dev", protocol.ServiceACME); err != nil || w.containers.running(devACMEUnit) {
		t.Fatalf("stop: %v", err)
	}
	w.startACME("dev")
	same("stopped and started,")
	w.restart()
	w.containers.reboot()
	w.netd.reboot()
	if _, err := w.client.MakeNetwork(ctxTests, "dev"); err != nil {
		t.Fatal(err)
	}
	same("after a restart of the workstation,")
}

func TestTheACMEServiceStopsAndStartsWithTheDNSService(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.startACME("dev")
	if _, err := w.client.StopService(ctxTests, "dev", protocol.ServiceDNS); err != nil {
		t.Fatal(err)
	}
	if w.containers.running(devACMEUnit) {
		t.Error("the ACME service runs without the DNS service it proves names with")
	}
	if _, err := w.client.StartService(ctxTests, "dev", protocol.ServiceDNS); err != nil || w.showACME("dev").State != protocol.ServiceRunning {
		t.Errorf("after the DNS service's start: %s, %v", w.showACME("dev").State, err)
	}
	if _, err := w.client.StopService(ctxTests, "dev", protocol.ServiceDNS); err != nil {
		t.Fatal(err)
	}
	w.startACME("dev")
	if !w.containers.running(devDNSUnit) || w.ownNetwork(devDNSUnit) == nil {
		t.Error("the ACME service's start did not start the DNS service")
	}
}

func TestAnACMEServicesCAIsSignedAgainWhenItNearsItsEndOrTheEnginesCAChanges(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.startACME("dev")
	first := w.acmeCAs("dev")[0]
	signedAgain := func(when string, before *x509.Certificate) *x509.Certificate {
		t.Helper()
		starts := w.containers.acme.starts
		w.startACME("dev")
		now := w.acmeCAs("dev")
		if now[0].Equal(before) || !bytes.Equal(now[0].RawSubjectPublicKeyInfo, before.RawSubjectPublicKeyInfo) {
			t.Errorf("%s the CA has no new certificate for the same key", when)
		}
		if w.containers.acme.starts != starts+1 {
			t.Errorf("%s the running service did not start again with its new certificate", when)
		}
		return now[0]
	}
	w.engine.now = func() time.Time { return first.NotAfter.Add(-acmeCARenewal + time.Hour) }
	second := signedAgain("near its end,", first)
	w.engine.now = time.Now
	w.netd.mu.Lock()
	w.netd.trusted = nil
	w.netd.mu.Unlock()
	signedAgain("with a new CA of the engine,", second)
	if w.showACME("dev").Root != w.showCA().Certificate {
		t.Error("the service does not show the new root")
	}
}

func TestAnACMEServiceThatDoesNotComeUpLeavesItsNamespaceRunning(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.containers.taken[devACME] = true
	if _, err := w.client.StartService(ctxTests, "dev", protocol.ServiceACME); code(err) != protocol.CodeConflict {
		t.Fatalf("a start with its port taken: %v", err)
	}
	if _, err := w.client.Service(ctxTests, "dev", protocol.ServiceACME); code(err) != protocol.CodeNotFound {
		t.Errorf("the refused service is recorded: %v", err)
	}
	delete(w.containers.taken, devACME)
	w.containers.acme.silent = true
	if _, err := w.client.StartService(ctxTests, "dev", protocol.ServiceACME); err == nil || !strings.Contains(err.Error(), "journalctl --user -u "+devACMEUnit) {
		t.Fatalf("a start that does not answer: %v", err)
	}
	if _, err := w.client.MakeNetwork(ctxTests, "dev"); err != nil {
		t.Errorf("the namespace does not come up beside it: %v", err)
	}
	if s := w.showACME("dev"); s.State != protocol.ServiceFailed || w.containers.running(devACMEUnit) || !w.containers.running(devDNSUnit) {
		t.Errorf("the service is %s; units: ACME %t, DNS %t", s.State, w.containers.running(devACMEUnit), w.containers.running(devDNSUnit))
	}
	w.containers.acme.silent = false
	if s := w.startACME("dev"); s.State != protocol.ServiceRunning {
		t.Errorf("started again: %s", s.State)
	}
}

func TestTheEngineKeepsACertificateUntilItNearsItsEnd(t *testing.T) {
	w := certifiedWorld(t)
	names := []string{"s3.dev.internal", "*.s3.dev.internal"}
	first := w.mustCertify("dev", names...)
	ca, _ := w.recordedCA()
	if err := checkCertificate(first, ca.Root, names, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := checkCertificate(first, ca.Root, names, time.Now().Add(certificateLifetime+time.Hour)); err == nil {
		t.Error("the certificate outlasts 30 days")
	}
	w.restart()
	if again := w.mustCertify("dev", names[1], names[0]); !bytes.Equal(again.Chain, first.Chain) || w.containers.acme.orders != 1 {
		t.Errorf("%d orders for one certificate with its whole life left", w.containers.acme.orders)
	}
	w.engine.now = func() time.Time { return time.Now().Add(certificateLifetime - certificateRenewal - time.Hour) }
	if again := w.mustCertify("dev", names...); !bytes.Equal(again.Chain, first.Chain) {
		t.Error("a certificate with more than 10 days left was replaced")
	}
	w.engine.now = func() time.Time { return time.Now().Add(certificateLifetime - certificateRenewal + time.Hour) }
	renewed := w.mustCertify("dev", names...)
	if bytes.Equal(renewed.Chain, first.Chain) || bytes.Equal(renewed.Key, first.Key) {
		t.Error("a certificate with under 10 days left was kept")
	}
	w.engine.now = time.Now
	if other := w.mustCertify("dev", "web.dev.internal"); checkCertificate(other, ca.Root, []string{"web.dev.internal"}, time.Now()) != nil {
		t.Error("other names got the certificate held")
	}
}

func TestACertificateNeedsAZoneOfTheNamespaceAndItsACMEService(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.mustCreate("ops", "203.0.113.1/24")
	w.mustZone("dev", "dev.internal")
	w.mustZone("ops", "ops.internal")
	w.startGit("dev")
	if _, err := w.certify("dev", "s3.dev.internal"); code(err) != protocol.CodeNotFound || !strings.Contains(err.Error(), "service start acme --namespace dev") {
		t.Fatalf("without an ACME service: %v", err)
	}
	w.startACME("dev")
	for _, names := range [][]string{{"s3.ops.internal"}, {"s3.dev.internal", "s3.ops.internal"}, {"example.com"}, {"evildev.internal"}, {"198.51.100.1"}, {"*.*.dev.internal"}, {}} {
		if _, err := w.certify("dev", names...); code(err) != protocol.CodeInvalid {
			t.Errorf("%v: %v", names, err)
		}
	}
	if _, err := w.client.StopService(ctxTests, "dev", protocol.ServiceACME); err != nil {
		t.Fatal(err)
	}
	w.mustCertify("dev", "dev.internal", "*.dev.internal")
	if !w.containers.running(devACMEUnit) {
		t.Error("a stopped ACME service was not started for the certificate")
	}
}

func TestTheACMEServiceItselfRefusesNamesOutsideItsNamespacesZones(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.mustCreate("ops", "203.0.113.1/24")
	w.mustZone("ops", "ops.internal")
	w.startGit("dev")
	w.startACME("dev")
	w.refusesNames("dev", "web.dev.internal", "ops.internal", "example.com")
	w.mustZone("dev", "dev.internal")
	w.mustCertify("dev", "dev.internal", "*.dev.internal", "a.b.c.dev.internal")
	w.refusesNames("dev", "web.ops.internal", "evildev.internal", "internal", "example.com", "198.51.100.1")
	if _, err := w.client.RemoveZone(ctxTests, "dev", "dev.internal"); err != nil {
		t.Fatal(err)
	}
	w.refusesNames("dev", "web.dev.internal")
}

func TestTheACMEServiceIsOnItsDNSServicesOwnNetworkWheneverItRuns(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.mustZone("dev", "dev.internal")
	w.startGit("dev")
	onOwn := func(when string) {
		t.Helper()
		if !w.containers.running(devACMEUnit) || w.ownNetwork(devDNSUnit) == nil {
			t.Errorf("%s the ACME service does not run on a network its DNS service has for itself", when)
		}
	}
	w.startACME("dev")
	onOwn("started,")
	if err := os.Remove(filepath.Join(w.engine.services.folder("dev", protocol.ServiceDNS), "etc", "named.conf")); err != nil {
		t.Fatal(err)
	}
	if err := w.client.RemoveService(ctxTests, "dev", protocol.ServiceACME); err != nil {
		t.Fatal(err)
	}
	if w.ownNetwork(devDNSUnit) != nil || !w.containers.listening(devDNS) {
		t.Error("removed while the DNS service's configuration was gone, it leaves the DNS service on a network of its own")
	}
	w.startACME("dev")
	onOwn("removed and started again,")
	w.mustZone("dev", "more.internal")
	onOwn("with another zone,")
	w.containers.fail(devDNSUnit)
	if _, err := w.client.StartService(ctxTests, "dev", protocol.ServiceDNS); err != nil {
		t.Fatal(err)
	}
	onOwn("after a failure of the DNS service,")
	w.netd.reboot()
	if _, err := w.client.MakeNetwork(ctxTests, "dev"); err != nil {
		t.Fatal(err)
	}
	onOwn("with the namespace's network made again,")
	w.mustCertify("dev", "web.dev.internal")
}

func TestOnTheWorkstationsNetworkTheACMEServiceProvesNoName(t *testing.T) {
	w := certifiedWorld(t)
	w.mustCertify("dev", "web.dev.internal")
	w.containers.mu.Lock()
	w.containers.units[devDNSUnit].container.Network = nil
	w.containers.mu.Unlock()
	key, _, err := newKey()
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.engine.services.ACME.Obtain(ctxTests, ACMEServer{At: devACME}, ACMEOrder{Names: []string{"web.dev.internal"}, Key: key,
		Zone: dnsZone{At: devDNS, Name: "dev.internal", KeyName: "dev", Secret: w.showDNS("dev").Key.Secret}})
	if err == nil || !strings.Contains(err.Error(), "do not reach the DNS service") {
		t.Errorf("a name was proven through the workstation's resolver: %v", err)
	}
}

func TestAZoneChangeTheACMEServiceDoesNotTakeSaysWhatWasDone(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.startACME("dev")
	w.containers.acme.silent = true
	_, err := w.client.AddZone(ctxTests, "dev", "dev.internal")
	if err == nil || !strings.Contains(err.Error(), "the zone dev.internal was added, but") || !strings.Contains(err.Error(), "run autark8s-dev service start acme --namespace dev") {
		t.Errorf("a zone added beside an ACME service that does not come back: %v", err)
	}
	if zones, err := w.client.Zones(ctxTests, "dev"); err != nil || !slices.Equal(zones, []string{"dev.internal"}) || w.showACME("dev").State != protocol.ServiceFailed {
		t.Errorf("zones %v, %v; the ACME service is %s", zones, err, w.showACME("dev").State)
	}
	w.containers.acme.silent = false
	w.startACME("dev")
	w.containers.acme.silent = true
	_, err = w.client.RemoveZone(ctxTests, "dev", "dev.internal")
	if err == nil || !strings.Contains(err.Error(), "the zone dev.internal was removed, but") {
		t.Errorf("a zone removed beside an ACME service that does not come back: %v", err)
	}
	if zones, err := w.client.Zones(ctxTests, "dev"); err != nil || len(zones) != 0 {
		t.Errorf("zones after the removal: %v, %v", zones, err)
	}
}

func TestAZoneChangeLeavesAStoppedACMEServiceStopped(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.startACME("dev")
	if _, err := w.client.StopService(ctxTests, "dev", protocol.ServiceACME); err != nil {
		t.Fatal(err)
	}
	w.mustZone("dev", "dev.internal")
	if w.containers.running(devACMEUnit) {
		t.Error("adding a zone started a stopped ACME service")
	}
}

func TestACertificateUnderAReplacedCAIsReplaced(t *testing.T) {
	w := certifiedWorld(t)
	first := w.mustCertify("dev", "s3.dev.internal")
	w.netd.mu.Lock()
	w.netd.trusted = nil
	w.netd.mu.Unlock()
	second := w.mustCertify("dev", "s3.dev.internal")
	ca, _ := w.recordedCA()
	if bytes.Equal(first.Chain, second.Chain) || checkCertificate(second, ca.Root, []string{"s3.dev.internal"}, time.Now()) != nil {
		t.Error("the certificate does not chain to the root the workstation trusts now")
	}
}

func TestTheACMEKeysAreInNoAnswerOrFailure(t *testing.T) {
	w := certifiedWorld(t)
	made := w.mustCertify("dev", "s3.dev.internal")
	rec, _, err := w.engine.store.service(ctxTests, "dev", protocol.ServiceACME)
	if err != nil || rec.Secret == "" {
		t.Fatalf("the record: %v", err)
	}
	dns := w.showDNS("dev").Key.Secret
	w.containers.acme.refuse = &protocol.Error{Code: protocol.CodeInternal, Message: "refused"}
	_, failure := w.certify("dev", "web.dev.internal")
	if failure == nil {
		t.Fatal("a refused order did not fail")
	}
	w.containers.acme.silent = true
	if _, err := w.client.StopService(ctxTests, "dev", protocol.ServiceACME); err != nil {
		t.Fatal(err)
	}
	_, notStarted := w.client.StartService(ctxTests, "dev", protocol.ServiceACME)
	if notStarted == nil {
		t.Fatal("a silent service started")
	}
	body := func(pkcs8 []byte) string {
		return strings.Split(string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8})), "\n")[1]
	}
	for _, answer := range []string{w.rawGet(protocol.ServicesPath), w.rawGet(protocol.ServicePath("dev", protocol.ServiceACME)), failure.Error(), notStarted.Error()} {
		for what, secret := range map[string]string{"the CA's key": rec.Secret[:40], "the certificate's key": body(made.Key), "the TSIG secret": dns} {
			if strings.Contains(answer, secret) {
				t.Errorf("%s is in %q", what, answer)
			}
		}
	}
}

func TestACertificateIsOrderedInTheClosestZoneOfItsNames(t *testing.T) {
	for _, zones := range [][]string{{"dev.internal", "s3.dev.internal"}, {"s3.dev.internal", "dev.internal"}} {
		if zone, err := zoneOf(zones, []string{"s3.dev.internal", "*.s3.dev.internal"}); err != nil || zone != "s3.dev.internal" {
			t.Errorf("of %v: %s, %v", zones, zone, err)
		}
	}
}
