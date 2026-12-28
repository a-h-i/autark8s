// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

const devS3Unit = "autark8s-dev-s3-dev.service"

// s3World is a world with namespace dev.
func s3World(t *testing.T) *world {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	return w
}

func (w *world) startS3(namespace string) protocol.Service {
	w.t.Helper()
	s, err := w.client.StartService(ctxTests, namespace, protocol.ServiceS3)
	if err != nil {
		w.t.Fatalf("service start s3: %v", err)
	}
	return s
}

func (w *world) showS3(namespace string) protocol.Service {
	w.t.Helper()
	s, err := w.client.Service(ctxTests, namespace, protocol.ServiceS3)
	if err != nil {
		w.t.Fatalf("service show s3: %v", err)
	}
	return s
}

func (w *world) stopService(kind protocol.ServiceKind) {
	w.t.Helper()
	if _, err := w.client.StopService(ctxTests, "dev", kind); err != nil {
		w.t.Fatalf("service stop %s: %v", kind, err)
	}
}

func (w *world) mustBucket(name string, objectLock bool) []protocol.Bucket {
	w.t.Helper()
	buckets, err := w.client.AddBucket(ctxTests, "dev", name, protocol.BucketSpec{ObjectLock: objectLock})
	if err != nil {
		w.t.Fatalf("bucket add %s: %v", name, err)
	}
	return buckets
}

// served is the chain dev's running S3 service sends.
func (w *world) served() []*x509.Certificate {
	w.t.Helper()
	r := w.containers.s3.unit(devS3Unit)
	if r == nil {
		w.t.Fatal("no S3 service runs")
	}
	conn, err := tls.Dial("tcp", r.server.Listener.Addr().String(), &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		w.t.Fatal(err)
	}
	defer conn.Close()
	return conn.ConnectionState().PeerCertificates
}

func TestStartingS3MakesTheACMEServiceAndServesItsCertificateAtItsNames(t *testing.T) {
	w := s3World(t)
	if _, err := w.client.Service(ctxTests, "dev", protocol.ServiceS3); code(err) != protocol.CodeNotFound || !strings.Contains(err.Error(), "service start s3 --namespace dev") {
		t.Fatalf("show before a start: %v", err)
	}
	started := w.startS3("dev")
	if started.State != protocol.ServiceRunning || started.Address != "198.51.100.1:9000" || started.Endpoint != "https://s3."+devSuffix+":9000" {
		t.Errorf("started %+v", started)
	}
	if !slices.Equal(started.Made, []protocol.ServiceKind{protocol.ServiceACME}) || !w.containers.running(devACMEUnit) {
		t.Errorf("the start says it made %v, and the ACME service runs: %t", started.Made, w.containers.running(devACMEUnit))
	}
	chain := w.served()
	if len(chain) != 3 || !slices.Equal(chain[0].DNSNames, []string{"s3." + devSuffix, "*.s3." + devSuffix}) || len(chain[0].IPAddresses) != 0 {
		t.Errorf("it serves %d certificates, the first for %v and %v", len(chain), chain[0].DNSNames, chain[0].IPAddresses)
	}
	if started.CertificateEnds == nil || !started.CertificateEnds.Equal(chain[0].NotAfter) {
		t.Errorf("its certificate ends %v, and it says %v", chain[0].NotAfter, started.CertificateEnds)
	}
	for _, name := range []string{"s3." + devSuffix, "*.s3." + devSuffix} {
		if at := w.containers.s3.point(name); at != netip.MustParseAddr("198.51.100.1") {
			t.Errorf("%s is at %v", name, at)
		}
	}
	listed, err := w.client.Services(ctxTests, "dev")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range listed {
		if s.Kind == protocol.ServiceS3 && (s.CertificateEnds == nil || !s.CertificateEnds.Equal(chain[0].NotAfter)) {
			t.Errorf("its certificate ends %v, and the list says %v", chain[0].NotAfter, s.CertificateEnds)
		}
	}
	if again := w.startS3("dev"); len(again.Made) != 0 || w.containers.s3.starts != 1 {
		t.Errorf("started again it says it made %v, after %d starts of its container", again.Made, w.containers.s3.starts)
	}
}

func TestS3StartsAStoppedACMEService(t *testing.T) {
	w := s3World(t)
	w.startACME("dev")
	w.stopService(protocol.ServiceACME)
	if started := w.startS3("dev"); len(started.Made) != 0 || !w.containers.running(devACMEUnit) {
		t.Errorf("the start says it made %v, and the ACME service runs: %t", started.Made, w.containers.running(devACMEUnit))
	}
}

func TestAnS3StartThatFailsSaysTheACMEServiceWasMade(t *testing.T) {
	w := s3World(t)
	w.containers.startFailure, w.containers.failing = &protocol.Error{Code: protocol.CodeInternal, Message: "systemd-run could not start it"}, S3Image
	_, err := w.client.StartService(ctxTests, "dev", protocol.ServiceS3)
	if code(err) != protocol.CodeInternal || !strings.Contains(err.Error(), "systemd-run could not start it") || !strings.Contains(err.Error(), "ACME service made for it stays") {
		t.Fatalf("a start that fails: %v", err)
	}
	if s := w.showS3("dev"); s.State != protocol.ServiceFailed {
		t.Errorf("it is listed as %s", s.State)
	}
	if ns, err := w.client.MakeNetwork(ctxTests, "dev"); err != nil || !ns.NetworkExists {
		t.Errorf("namespace up with an S3 service that does not come up: %+v, %v", ns, err)
	}
}

func TestAStartKeepsARunningS3ServiceThatDoesNotAnswer(t *testing.T) {
	w := s3World(t)
	w.startS3("dev")
	w.containers.s3.stop(devS3Unit)
	if s := w.startS3("dev"); s.State != protocol.ServiceRunning || w.containers.s3.starts != 1 {
		t.Errorf("it is %s after %d starts", s.State, w.containers.s3.starts)
	}
}

func TestBucketsAndTheKeyPairOutlastARestartAndGoWithTheService(t *testing.T) {
	w := s3World(t)
	w.startS3("dev")
	key := *w.showS3("dev").AccessKey
	if key.ID == "" || len(key.Secret) < 20 {
		t.Fatalf("the key pair %+v", key)
	}
	made := w.mustBucket("state", false)
	same := func(when string) {
		t.Helper()
		if held := *w.showS3("dev").AccessKey; held != key {
			t.Errorf("%s the key pair is another", when)
		}
		if buckets, err := w.client.Buckets(ctxTests, "dev"); err != nil || !slices.Equal(buckets, made) {
			t.Errorf("%s the buckets are %v, %v", when, buckets, err)
		}
	}
	w.stopService(protocol.ServiceS3)
	w.startS3("dev")
	same("after a stop and a start")
	w.insides.reboot()
	w.containers.reboot()
	if _, err := w.client.MakeNetwork(ctxTests, "dev"); err != nil {
		t.Fatal(err)
	}
	same("after a restart of the workstation")
	if err := w.client.RemoveService(ctxTests, "dev", protocol.ServiceS3); err != nil {
		t.Fatal(err)
	}
	if at := w.containers.s3.point("s3." + devSuffix); at.IsValid() || w.containers.running(devS3Unit) {
		t.Errorf("after its removal its name is at %v, and it runs: %t", at, w.containers.running(devS3Unit))
	}
	w.startS3("dev")
	if held := *w.showS3("dev").AccessKey; held.Secret == key.Secret {
		t.Error("a service made again has the removed one's secret key")
	}
	if buckets, err := w.client.Buckets(ctxTests, "dev"); err != nil || len(buckets) != 0 {
		t.Errorf("a service made again holds %v, %v", buckets, err)
	}
}

func TestS3IsNotRemovedWhileNoDNSServiceCanDropItsNames(t *testing.T) {
	w := s3World(t)
	w.startS3("dev")
	w.stopService(protocol.ServiceDNS)
	if err := w.client.RemoveService(ctxTests, "dev", protocol.ServiceS3); code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), "service start dns --namespace dev") {
		t.Errorf("a removal without the DNS service: %v", err)
	}
	if !w.containers.running(devS3Unit) {
		t.Error("the refused removal stopped it")
	}
	if err := w.client.RemoveNamespace(ctxTests, "dev"); err != nil || w.containers.running(devS3Unit) {
		t.Errorf("the namespace's removal: %v, and its S3 service runs: %t", err, w.containers.running(devS3Unit))
	}
}

func TestAStartReplacesACertificateNearItsEndAndServesTheNewOne(t *testing.T) {
	w := s3World(t)
	w.startS3("dev")
	first := w.served()[0]
	w.engine.now = func() time.Time { return first.NotAfter.Add(-certificateRenewal - time.Hour) }
	w.startS3("dev")
	if !w.served()[0].Equal(first) || w.containers.s3.starts != 1 {
		t.Errorf("a start with over 10 days left replaced the certificate, or started the container again (%d starts)", w.containers.s3.starts)
	}
	w.engine.now = func() time.Time { return first.NotAfter.Add(-certificateRenewal + time.Hour) }
	if w.startS3("dev"); w.served()[0].Equal(first) {
		t.Error("a running service started with under 10 days left serves its old certificate")
	}
}

func TestARunningServiceGoesOnWithItsCertificateWhenDNSRefusesItsNames(t *testing.T) {
	for _, c := range []struct {
		kind   protocol.ServiceKind
		unit   string
		served func(*world) []*x509.Certificate
	}{
		{protocol.ServiceS3, devS3Unit, (*world).served},
		{protocol.ServiceRegistry, devRegistryUnit, (*world).registryServes},
		{protocol.ServiceOIDC, devOIDCUnit, (*world).issuerChain},
	} {
		t.Run(string(c.kind), func(t *testing.T) {
			w := s3World(t)
			if _, err := w.client.StartService(ctxTests, "dev", c.kind); err != nil {
				t.Fatal(err)
			}
			first := c.served(w)[0]
			w.engine.now = func() time.Time { return first.NotAfter.Add(-certificateRenewal + time.Hour) }
			w.engine.services.Points = func(context.Context, dnsZone, []string, netip.Addr) error {
				return &protocol.Error{Code: protocol.CodeInternal, Message: "the DNS service refused the update"}
			}
			_, err := w.client.StartService(ctxTests, "dev", c.kind)
			ends := "still runs. Its certificate ends " + first.NotAfter.UTC().Format(time.DateTime)
			if err == nil || !strings.Contains(err.Error(), "the DNS service refused the update") || !strings.Contains(err.Error(), ends) {
				t.Errorf("a start whose names are refused: %v, want one that says it %s", err, ends)
			}
			if !w.containers.running(c.unit) {
				t.Fatal("it was stopped")
			}
			held, _, err := w.engine.store.certificate(ctxTests, "dev", c.kind)
			if err != nil || !c.served(w)[0].Equal(first) || !bytes.HasPrefix(held.Chain, first.Raw) {
				t.Errorf("it serves its first certificate: %t, and the record holds that one: %t, %v",
					c.served(w)[0].Equal(first), bytes.HasPrefix(held.Chain, first.Raw), err)
			}
		})
	}
}

func TestABucketCommandWhoseRecordCannotBeReadSaysSo(t *testing.T) {
	w := s3World(t)
	w.startS3("dev")
	if _, err := w.engine.store.db.Exec("ALTER TABLE ca RENAME TO moved"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.client.Buckets(ctxTests, "dev"); code(err) != protocol.CodeInternal || !strings.Contains(err.Error(), "no such table: ca") {
		t.Errorf("bucket ls: %v", err)
	}
}

func TestAZoneAddedLeavesS3AtItsName(t *testing.T) {
	w := s3World(t)
	w.startS3("dev")
	w.mustZone("dev", "aaa")
	if s := w.startS3("dev"); s.Endpoint != "https://s3."+devSuffix+":9000" || w.containers.s3.starts != 1 {
		t.Errorf("a zone added moved it to %s, after %d starts", s.Endpoint, w.containers.s3.starts)
	}
}

func TestS3OutlastsItsACMEServiceAndItsNextStartMakesAnother(t *testing.T) {
	w := s3World(t)
	w.startS3("dev")
	first := w.served()[0]
	if err := w.client.RemoveService(ctxTests, "dev", protocol.ServiceACME); err != nil || !w.containers.running(devS3Unit) {
		t.Fatalf("service rm acme: %v, and the S3 service runs: %t", err, w.containers.running(devS3Unit))
	}
	if _, err := w.client.Buckets(ctxTests, "dev"); err != nil {
		t.Errorf("without the ACME service: %v", err)
	}
	if started := w.startS3("dev"); !slices.Equal(started.Made, []protocol.ServiceKind{protocol.ServiceACME}) || !w.served()[0].Equal(first) {
		t.Errorf("its next start made %v, and kept its certificate: %t", started.Made, w.served()[0].Equal(first))
	}
}

func TestBucketsAreMadeSetAndRemoved(t *testing.T) {
	w := s3World(t)
	if _, err := w.client.Buckets(ctxTests, "dev"); code(err) != protocol.CodeNotFound {
		t.Errorf("the buckets of a namespace without the service: %v", err)
	}
	w.startS3("dev")
	w.mustBucket("plain", false)
	plain, locked := protocol.Bucket{Name: "plain", Versioning: protocol.VersioningOff}, protocol.Bucket{Name: "locked", Versioning: protocol.VersioningOn, ObjectLock: true}
	if buckets := w.mustBucket("locked", true); !slices.Equal(buckets, []protocol.Bucket{locked, plain}) {
		t.Errorf("made %v", buckets)
	}
	if buckets := w.mustBucket("locked", true); !slices.Equal(buckets, []protocol.Bucket{locked, plain}) {
		t.Errorf("added again: %v", buckets)
	}
	for name, lock := range map[string]bool{"plain": true, "locked": false} {
		if _, err := w.client.AddBucket(ctxTests, "dev", name, protocol.BucketSpec{ObjectLock: lock}); code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), "object lock") {
			t.Errorf("%s added again with object lock %t: %v", name, lock, err)
		}
	}
	for _, versioning := range []protocol.Versioning{protocol.VersioningOn, protocol.VersioningSuspended} {
		plain.Versioning = versioning
		if buckets, err := w.client.SetBucketVersioning(ctxTests, "dev", "plain", versioning); err != nil || !slices.Equal(buckets, []protocol.Bucket{locked, plain}) {
			t.Errorf("set to %s: %v, %v", versioning, buckets, err)
		}
	}
	if _, err := w.client.SetBucketVersioning(ctxTests, "dev", "locked", protocol.VersioningSuspended); code(err) != protocol.CodeRefused || !strings.Contains(err.Error(), "has object lock") {
		t.Errorf("a locked bucket suspended: %v", err)
	}
	if _, err := w.client.SetBucketVersioning(ctxTests, "dev", "plain", protocol.VersioningOff); code(err) != protocol.CodeInvalid {
		t.Errorf("versioning set to off: %v", err)
	}
	if _, err := w.client.SetBucketVersioning(ctxTests, "dev", "nothing", protocol.VersioningOn); code(err) != protocol.CodeNotFound {
		t.Errorf("the versioning of no bucket: %v", err)
	}
	w.containers.s3.unit(devS3Unit).change(t, "locked", func(b *fakeBucket) { b.Filled = true })
	if _, err := w.client.RemoveBucket(ctxTests, "dev", "locked"); code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), "is not empty") {
		t.Errorf("a bucket with objects removed: %v", err)
	}
	for range 2 {
		if buckets, err := w.client.RemoveBucket(ctxTests, "dev", "plain"); err != nil || !slices.Equal(buckets, []protocol.Bucket{locked}) {
			t.Errorf("removed: %v, %v", buckets, err)
		}
	}
	w.stopService(protocol.ServiceS3)
	if _, err := w.client.Buckets(ctxTests, "dev"); code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), "service start s3 --namespace dev") {
		t.Errorf("the buckets of a stopped service: %v", err)
	}
}

func TestABucketsNameIsOneLabelTheServiceTakes(t *testing.T) {
	w := s3World(t)
	w.startS3("dev")
	for _, name := range []string{"ab", "a.b", "Upper", "-ab", "ab-", "a_b", strings.Repeat("a", 64), "rustfs"} {
		if _, err := w.client.AddBucket(ctxTests, "dev", name, protocol.BucketSpec{}); code(err) != protocol.CodeInvalid {
			t.Errorf("%q: %v", name, err)
		}
	}
	// A client names its buckets as S3 lets it.
	w.containers.s3.unit(devS3Unit).change(t, "with.dots", func(*fakeBucket) {})
	if buckets, err := w.client.Buckets(ctxTests, "dev"); err != nil || len(buckets) != 1 || buckets[0].Name != "with.dots" {
		t.Errorf("a client's bucket is listed as %v, %v", buckets, err)
	}
}

func TestTheS3SecretIsShownOnlyByShow(t *testing.T) {
	w := s3World(t)
	w.startS3("dev")
	secret := w.showS3("dev").AccessKey.Secret
	if !strings.Contains(w.rawGet(protocol.ServicePath("dev", protocol.ServiceS3)), secret) {
		t.Fatal("show does not carry the secret key")
	}
	w.containers.mu.Lock()
	ct := w.containers.units[devS3Unit].container
	w.containers.mu.Unlock()
	w.stopService(protocol.ServiceS3)
	w.containers.startFailure, w.containers.failing = &protocol.Error{Code: protocol.CodeInternal, Message: "systemd-run could not start it"}, S3Image
	_, failure := w.client.StartService(ctxTests, "dev", protocol.ServiceS3)
	if failure == nil {
		t.Fatal("the start did not fail")
	}
	for what, text := range map[string]string{"the list": w.rawGet(protocol.ServicesPath), "a failure": failure.Error(),
		"the container's command and environment": strings.Join(append(ct.Command, ct.Env...), " ")} {
		if strings.Contains(text, secret) {
			t.Errorf("%s carries the secret key: %s", what, text)
		}
	}
}

func TestAnotherKeyPairIsRefused(t *testing.T) {
	w := s3World(t)
	w.startS3("dev")
	ns, err := w.engine.recorded(ctxTests, "dev")
	if err != nil {
		t.Fatal(err)
	}
	rec, err := w.engine.recordedService(ctxTests, "dev", protocol.ServiceS3)
	if err != nil {
		t.Fatal(err)
	}
	rec.Secret = "another"
	server, err := w.engine.s3Server(ctxTests, ns, rec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.engine.services.S3.Buckets(ctxTests, server); !refusedWith(err, "SignatureDoesNotMatch") {
		t.Errorf("another secret key: %v", err)
	}
}

func TestTheS3ClientRefusesAnotherRootsCertificateAndOneForAnotherName(t *testing.T) {
	w := s3World(t)
	w.startS3("dev")
	ns, err := w.engine.recorded(ctxTests, "dev")
	if err != nil {
		t.Fatal(err)
	}
	rec, err := w.engine.recordedService(ctxTests, "dev", protocol.ServiceS3)
	if err != nil {
		t.Fatal(err)
	}
	server, err := w.engine.s3Server(ctxTests, ns, rec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.engine.services.S3.Buckets(ctxTests, server); err != nil {
		t.Fatalf("its own certificate: %v", err)
	}
	other := newWorld(t)
	other.showCA()
	ca, _ := other.recordedCA()
	distrusting, renamed := server, server
	distrusting.Root, renamed.Name = ca.Root, "s3."+suffixOf("ops")
	var unknown x509.UnknownAuthorityError
	if _, err := w.engine.services.S3.Buckets(ctxTests, distrusting); !errors.As(err, &unknown) {
		t.Errorf("a certificate under another root: %v", err)
	}
	var mismatch x509.HostnameError
	if _, err := w.engine.services.S3.Buckets(ctxTests, renamed); !errors.As(err, &mismatch) {
		t.Errorf("a certificate for another name: %v", err)
	}
}

func TestABucketCommandAfterTheCAIsReplacedNamesTheStartThatRepairsIt(t *testing.T) {
	w := s3World(t)
	w.startS3("dev")
	made := w.mustBucket("state", false)
	w.netd.mu.Lock()
	w.netd.trusted = nil
	w.netd.mu.Unlock()
	w.showCA()
	_, listed := w.client.Buckets(ctxTests, "dev")
	_, added := w.client.AddBucket(ctxTests, "dev", "logs", protocol.BucketSpec{})
	for what, err := range map[string]error{"bucket ls": listed, "bucket add": added} {
		if code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), "service start s3 --namespace dev") || strings.Contains(err.Error(), "x509") {
			t.Errorf("%s: %v", what, err)
		}
	}
	w.startS3("dev")
	if buckets, err := w.client.Buckets(ctxTests, "dev"); err != nil || !slices.Equal(buckets, made) {
		t.Errorf("after the start it names: %v, %v", buckets, err)
	}
}

// The signatures AWS publishes for its example requests ("Signature Calculations for the Authorization Header").
func TestARequestIsSignedAsAWSDocuments(t *testing.T) {
	at := time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)
	for query, want := range map[string]string{
		"lifecycle=":          "fea454ca298b7da1c68078a5d1bdbfbbe0d65c699e0f91ac7a200a0136783543",
		"max-keys=2&prefix=J": "34b48302e7b5fa45bde8084f4b7868a86f0a534bc59db6670ed5711ef69dc6f7",
	} {
		request, err := http.NewRequest(http.MethodGet, "https://examplebucket.s3.amazonaws.com/?"+query, nil)
		if err != nil {
			t.Fatal(err)
		}
		signS3(request, nil, "AKIAIOSFODNN7EXAMPLE", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", at)
		if got := request.Header.Get("Authorization"); !strings.HasSuffix(got, "SignedHeaders=host;x-amz-content-sha256;x-amz-date,Signature="+want) {
			t.Errorf("%s: %s", query, got)
		}
	}
}
