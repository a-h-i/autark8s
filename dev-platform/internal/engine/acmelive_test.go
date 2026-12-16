// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// TestLiveCertificates is the part of dev-platform/tests/acme-live/run that no command reaches: the certificates the
// engine gets for itself. The run stops its engine, names its namespace, a zone of it and a folder for the second
// certificate, and runs this on its engine's own record.
func TestLiveCertificates(t *testing.T) {
	name, zone, out := os.Getenv("ACME_LIVE_NAMESPACE"), os.Getenv("ACME_LIVE_ZONE"), os.Getenv("ACME_LIVE_OUT")
	if name == "" || zone == "" || out == "" {
		t.Skip("run by dev-platform/tests/acme-live/run, on a namespace with an ACME service")
	}
	ctx := context.Background()
	dir, err := StateDir()
	if err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	socket, err := protocol.EngineSocket()
	if err != nil {
		t.Fatal(err)
	}
	e := New(store, protocol.NewNetClient(protocol.NetSocket), NewSysfs(), HeldInsides{}, ServerHost{}, NewServiceHost(dir, filepath.Dir(socket)))
	ns, err := e.recorded(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"engine." + zone, "*.engine." + zone}
	certify := func(when string) certificateRecord {
		t.Helper()
		rec, err := e.certificate(ctx, ns, protocol.ServiceDNS, names)
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		chain, err := x509.ParseCertificates(rec.Chain)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: serial %x, until %s, %d certificates in the chain", when, chain[0].SerialNumber, chain[0].NotAfter.Format(time.RFC3339), len(chain))
		return rec
	}
	first := certify("the first")
	if again := certify("asked again"); !bytes.Equal(again.Chain, first.Chain) {
		t.Error("a certificate with its whole life left was replaced")
	}
	e.now = func() time.Time { return time.Now().Add(19 * 24 * time.Hour) }
	if kept := certify("with 11 days left"); !bytes.Equal(kept.Chain, first.Chain) {
		t.Error("a certificate with 11 days left was replaced")
	}
	e.now = func() time.Time { return time.Now().Add(21 * 24 * time.Hour) }
	second := certify("with 9 days left")
	if bytes.Equal(second.Chain, first.Chain) || bytes.Equal(second.Key, first.Key) {
		t.Error("a certificate with 9 days left was kept")
	}
	e.now = time.Now
	if kept := certify("after the second"); !bytes.Equal(kept.Chain, second.Chain) {
		t.Error("the second certificate is not the one kept")
	}
	if rec, err := e.certificate(ctx, ns, protocol.ServiceDNS, []string{"example.com"}); err == nil {
		t.Errorf("a name in no zone of the namespace got %d bytes", len(rec.Chain))
	}
	var text bytes.Buffer
	chain, _ := x509.ParseCertificates(second.Chain)
	for _, certificate := range chain {
		_ = pem.Encode(&text, &pem.Block{Type: "CERTIFICATE", Bytes: certificate.Raw})
	}
	if err := writeFiles(out, map[string]string{"engine.pem": text.String(),
		"engine.key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: second.Key}))}); err != nil {
		t.Fatal(err)
	}
}
