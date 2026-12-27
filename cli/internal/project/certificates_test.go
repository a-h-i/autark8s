// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testCACert(t *testing.T, cn string) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: cn}, IsCA: true, BasicConstraintsValid: true,
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func writeProjectFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readCertificatesOf(t *testing.T, text string) (Certificates, error) {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, File), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return ReadCertificates(root)
}

func TestReadCertificatesReadsValidIssuers(t *testing.T) {
	t.Parallel()
	certs, err := readCertificatesOf(t, "certificates:\n"+
		"  issuers:\n"+
		"    letsencrypt-dns01:\n"+
		"      acme:\n"+
		"        server: https://acme-v02.api.letsencrypt.org/directory\n"+
		"        email: admin@example.com\n"+
		"        challenge: dns01\n"+
		"    company-ca:\n"+
		"      acme:\n"+
		"        server: https://acme.corp.internal:8443/acme/acme/directory\n"+
		"        challenge: dns01\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(certs.Issuers) != 2 {
		t.Fatalf("got %d issuers, want 2", len(certs.Issuers))
	}
	le := certs.Issuers[LetsEncryptDNS01].ACME
	if le == nil || le.Server != LetsEncryptProductionServer || le.Email != "admin@example.com" || le.Challenge != "dns01" {
		t.Errorf("letsencrypt-dns01: %+v", le)
	}
	ca := certs.Issuers["company-ca"].ACME
	if ca == nil || ca.Server != "https://acme.corp.internal:8443/acme/acme/directory" || ca.Email != "" || ca.Challenge != "dns01" {
		t.Errorf("company-ca: %+v", ca)
	}
}

func TestReadCertificatesAcceptsOmittedSection(t *testing.T) {
	t.Parallel()
	certs, err := readCertificatesOf(t, "dns: {}\n")
	if err != nil || len(certs.Issuers) != 0 {
		t.Fatalf("got %+v, %v", certs, err)
	}
}

func TestReadCertificatesAcceptsIPv6Server(t *testing.T) {
	t.Parallel()
	certs, err := readCertificatesOf(t, "certificates:\n"+
		"  issuers:\n"+
		"    local-ca:\n"+
		"      acme:\n"+
		"        server: https://[::1]:8443/acme/acme/directory\n"+
		"        challenge: dns01\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := certs.Issuers["local-ca"].ACME.Server; got != "https://[::1]:8443/acme/acme/directory" {
		t.Errorf("server = %q", got)
	}
}

func TestReadCertificatesRefusesInvalidDeclarations(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ yaml, want string }{
		"certificates null":        {"certificates: null\n", "certificates"},
		"certificates list":        {"certificates: []\n", "certificates"},
		"extra certificates key":   {"certificates: { issuers: { a: { acme: { server: https://acme.example.com/dir, challenge: dns01 } } }, extra: {} }\n", "certificates.extra"},
		"missing issuers":          {"certificates: {}\n", "certificates.issuers"},
		"issuers null":             {"certificates: { issuers: null }\n", "certificates.issuers"},
		"empty issuers":            {"certificates: { issuers: {} }\n", "certificates.issuers"},
		"uppercase issuer name":    {"certificates: { issuers: { Bad: { acme: { server: https://acme.example.com/dir, challenge: dns01 } } } }\n", "certificates.issuers.Bad"},
		"underscore issuer name":   {"certificates: { issuers: { bad_name: { acme: { server: https://acme.example.com/dir, challenge: dns01 } } } }\n", "certificates.issuers.bad_name"},
		"reserved selfsigned name": {"certificates: { issuers: { selfsigned: { acme: { server: https://acme.example.com/dir, challenge: dns01 } } } }\n", "selfsigned"},
		"empty issuer body":        {"certificates: { issuers: { a: {} } }\n", "certificates.issuers.a"},
		"unknown mechanism":        {"certificates: { issuers: { a: { ca: {} } } }\n", "certificates.issuers.a.ca"},
		"extra mechanism":          {"certificates: { issuers: { a: { acme: { server: https://acme.example.com/dir, challenge: dns01 }, other: {} } } }\n", "certificates.issuers.a"},
		"acme null":                {"certificates: { issuers: { a: { acme: null } } }\n", "certificates.issuers.a.acme"},
		"unknown acme key":         {"certificates: { issuers: { a: { acme: { server: https://acme.example.com/dir, challenge: dns01, extra: x } } } }\n", "certificates.issuers.a.acme.extra"},
		"missing server":           {"certificates: { issuers: { a: { acme: { challenge: dns01 } } } }\n", "certificates.issuers.a.acme.server"},
		"http server":              {"certificates: { issuers: { a: { acme: { server: http://acme.example.com/dir, challenge: dns01 } } } }\n", "certificates.issuers.a.acme.server"},
		"server userinfo":          {"certificates: { issuers: { a: { acme: { server: https://u:p@acme.example.com/dir, challenge: dns01 } } } }\n", "certificates.issuers.a.acme.server"},
		"server query":             {"certificates: { issuers: { a: { acme: { server: 'https://acme.example.com/dir?a=1', challenge: dns01 } } } }\n", "certificates.issuers.a.acme.server"},
		"server fragment":          {"certificates: { issuers: { a: { acme: { server: 'https://acme.example.com/dir#x', challenge: dns01 } } } }\n", "certificates.issuers.a.acme.server"},
		"server quote":             {"certificates: { issuers: { a: { acme: { server: 'https://acme.example.com/\"dir', challenge: dns01 } } } }\n", "certificates.issuers.a.acme.server"},
		"server whitespace":        {"certificates: { issuers: { a: { acme: { server: 'https://acme.example.com/a b', challenge: dns01 } } } }\n", "certificates.issuers.a.acme.server"},
		"server dollar":            {"certificates: { issuers: { a: { acme: { server: 'https://acme.example.com/${X}', challenge: dns01 } } } }\n", "certificates.issuers.a.acme.server"},
		"server empty host":        {"certificates: { issuers: { a: { acme: { server: https:///dir, challenge: dns01 } } } }\n", "certificates.issuers.a.acme.server"},
		"server non-string":        {"certificates: { issuers: { a: { acme: { server: 123, challenge: dns01 } } } }\n", "certificates.issuers.a.acme.server"},
		"email empty":              {"certificates: { issuers: { a: { acme: { server: https://acme.example.com/dir, email: '', challenge: dns01 } } } }\n", "certificates.issuers.a.acme.email"},
		"email null":               {"certificates: { issuers: { a: { acme: { server: https://acme.example.com/dir, email: null, challenge: dns01 } } } }\n", "certificates.issuers.a.acme.email"},
		"email invalid":            {"certificates: { issuers: { a: { acme: { server: https://acme.example.com/dir, email: nope, challenge: dns01 } } } }\n", "certificates.issuers.a.acme.email"},
		"email quote":              {"certificates: { issuers: { a: { acme: { server: https://acme.example.com/dir, email: 'a\"b@example.com', challenge: dns01 } } } }\n", "certificates.issuers.a.acme.email"},
		"email whitespace":         {"certificates: { issuers: { a: { acme: { server: https://acme.example.com/dir, email: 'a b@example.com', challenge: dns01 } } } }\n", "certificates.issuers.a.acme.email"},
		"email dollar":             {"certificates: { issuers: { a: { acme: { server: https://acme.example.com/dir, email: '${E}@example.com', challenge: dns01 } } } }\n", "certificates.issuers.a.acme.email"},
		"missing challenge":        {"certificates: { issuers: { a: { acme: { server: https://acme.example.com/dir } } } }\n", "certificates.issuers.a.acme.challenge"},
		"wrong challenge":          {"certificates: { issuers: { a: { acme: { server: https://acme.example.com/dir, challenge: http01 } } } }\n", "certificates.issuers.a.acme.challenge"},
		"non-string challenge":     {"certificates: { issuers: { a: { acme: { server: https://acme.example.com/dir, challenge: 1 } } } }\n", "certificates.issuers.a.acme.challenge"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := readCertificatesOf(t, tc.yaml)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestReadSettingsIgnoresMalformedCertificates(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, File), []byte("certificates: [not-a-map]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSettings(root); err != nil {
		t.Fatalf("ReadSettings failed on malformed certificates: %v", err)
	}
}

func TestReadCertificatesFollowsAliases(t *testing.T) {
	t.Parallel()
	certs, err := readCertificatesOf(t, "x-server: &s https://acme-v02.api.letsencrypt.org/directory\n"+
		"x-email: &e admin@example.com\n"+
		"certificates:\n"+
		"  issuers:\n"+
		"    letsencrypt-dns01:\n"+
		"      acme:\n"+
		"        server: *s\n"+
		"        email: *e\n"+
		"        challenge: dns01\n")
	if err != nil {
		t.Fatal(err)
	}
	le := certs.Issuers[LetsEncryptDNS01].ACME
	if le == nil || le.Server != LetsEncryptProductionServer || le.Email != "admin@example.com" || le.Challenge != "dns01" {
		t.Errorf("letsencrypt-dns01: %+v", le)
	}

	_, err = readCertificatesOf(t, "x-bad: &b http://insecure.example.com/dir\n"+
		"certificates:\n"+
		"  issuers:\n"+
		"    letsencrypt-dns01:\n"+
		"      acme:\n"+
		"        server: *b\n"+
		"        challenge: dns01\n")
	if err == nil || !strings.Contains(err.Error(), "certificates.issuers.letsencrypt-dns01.acme.server") {
		t.Fatalf("got %v, want server error", err)
	}
}

func TestReadCertificatesLoadsCARootsInOrderAndFollowsAliases(t *testing.T) {
	t.Parallel()
	a, b := testCACert(t, "ca-a"), testCACert(t, "ca-b")
	root := t.TempDir()
	writeProjectFile(t, root, "trust/a.pem", a)
	writeProjectFile(t, root, "trust/b.pem", b)
	writeProjectFile(t, root, File, "trust:\n"+
		"  roots: &roots\n"+
		"    - trust/b.pem\n"+
		"    - trust/a.pem\n"+
		"certificates:\n"+
		"  issuers:\n"+
		"    company-ca:\n"+
		"      acme:\n"+
		"        server: https://acme.corp.internal:8443/acme/acme/directory\n"+
		"        ca_roots: *roots\n"+
		"        challenge: dns01\n"+
		"    letsencrypt-dns01:\n"+
		"      acme:\n"+
		"        server: https://acme-v02.api.letsencrypt.org/directory\n"+
		"        challenge: dns01\n")
	certs, err := ReadCertificates(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(certs.Issuers["company-ca"].ACME.CABundle); got != b+a {
		t.Errorf("company-ca CABundle mismatch:\ngot:\n%s\nwant:\n%s", got, b+a)
	}
	if got := certs.Issuers[LetsEncryptDNS01].ACME.CABundle; len(got) != 0 {
		t.Errorf("letsencrypt-dns01 should have empty CABundle, got %d bytes", len(got))
	}
}

func TestReadCertificatesRefusesInvalidCARootsShapes(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]string{
		"explicit null":      "ca_roots:",
		"null":               "ca_roots: null",
		"empty list":         "ca_roots: []",
		"scalar":             "ca_roots: trust/a.pem",
		"mapping":            "ca_roots: { a: b }",
		"non-string element": "ca_roots: [1]",
		"empty string item":  "ca_roots: [\"\"]",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := readCertificatesOf(t, "certificates:\n"+
				"  issuers:\n"+
				"    corp:\n"+
				"      acme:\n"+
				"        server: https://acme.corp.internal/dir\n"+
				"        challenge: dns01\n"+
				"        "+tc+"\n")
			const want = "autark8s.yaml: certificates.issuers.corp.acme.ca_roots must be a list of paths"
			if err == nil || err.Error() != want {
				t.Errorf("got %v, want exact %q", err, want)
			}
		})
	}
}

func TestReadCertificatesReturnsTrustRootsErrorsUnwrappedInSortedOrder(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeProjectFile(t, root, "trust/bad.pem", "not pem\n")
	writeProjectFile(t, root, File, "certificates:\n"+
		"  issuers:\n"+
		"    zeta:\n"+
		"      acme:\n"+
		"        server: https://acme.corp.internal/dir\n"+
		"        challenge: dns01\n"+
		"        ca_roots: [trust/zeta-gone.pem]\n"+
		"    alpha:\n"+
		"      acme:\n"+
		"        server: https://acme.corp.internal/dir\n"+
		"        challenge: dns01\n"+
		"        ca_roots: [trust/bad.pem, trust/alpha-gone.pem]\n")
	_, err := ReadCertificates(root)
	want := "trust/bad.pem: holds no PEM block\ntrust/alpha-gone.pem: certificates.issuers.alpha.acme.ca_roots names it, but there is no such file"
	if err == nil || err.Error() != want {
		t.Fatalf("got %v, want exact %q", err, want)
	}
}

func TestReadCertificatesRefusesInvalidX509AndPrivateKeyWithoutLeaking(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	const sentinel = "MC4CAQAwBQYDK2VwBCIEISENTINELKEY"
	writeProjectFile(t, root, "trust/key.pem", testCACert(t, "ok")+"-----BEGIN "+"PRIVATE KEY-----\n"+sentinel+"\n-----END "+"PRIVATE KEY-----\n")
	writeProjectFile(t, root, "trust/not-x509.pem", "-----BEGIN CERTIFICATE-----\nAAAA+/8=\n-----END CERTIFICATE-----\n")
	writeProjectFile(t, root, File, "certificates:\n"+
		"  issuers:\n"+
		"    corp:\n"+
		"      acme:\n"+
		"        server: https://acme.corp.internal/dir\n"+
		"        challenge: dns01\n"+
		"        ca_roots: [trust/key.pem]\n")
	_, err := ReadCertificates(root)
	if err == nil || err.Error() != "trust/key.pem: block 2 is PRIVATE KEY, not a CERTIFICATE" {
		t.Fatalf("key: got %v", err)
	}
	if strings.Contains(err.Error(), sentinel) {
		t.Fatalf("key material leaked in error: %v", err)
	}
	writeProjectFile(t, root, File, "certificates:\n"+
		"  issuers:\n"+
		"    corp:\n"+
		"      acme:\n"+
		"        server: https://acme.corp.internal/dir\n"+
		"        challenge: dns01\n"+
		"        ca_roots: [trust/not-x509.pem]\n")
	_, err = ReadCertificates(root)
	if err == nil || err.Error() != "trust/not-x509.pem: block 1 is not an X.509 certificate" {
		t.Fatalf("x509: got %v", err)
	}
}
