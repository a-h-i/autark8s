// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
