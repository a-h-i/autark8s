// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package trustroots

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

// certificate is a self-signed CA certificate named cn, as PEM.
func certificate(t *testing.T, cn string) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: cn}, IsCA: true, BasicConstraintsValid: true,
		NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func write(t *testing.T, root, rel, text string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newProject is a project whose autark8s.yaml has the trust block, else none.
func newProject(t *testing.T, trust string) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, "autark8s.yaml", "repo: { url: ssh://git@git.example.com/o/p }\n"+trust)
	return root
}

func TestTwoFilesGiveTheirCertificatesInOrder(t *testing.T) {
	a, b, c := certificate(t, "a"), certificate(t, "b"), certificate(t, "c")
	root := newProject(t, "trust:\n  roots: [trust/b.pem, trust/ac.pem, trust/b.pem]\n")
	write(t, root, "trust/b.pem", "Subject: b\r\n"+strings.ReplaceAll(b, "\n", "\r\n"))
	write(t, root, "trust/ac.pem", a+"between\n"+c)
	got, err := Read(root)
	if err != nil || string(got) != b+a+c {
		t.Errorf("got %v\n%s", err, got)
	}
}

func TestNoTrustKeyGivesNone(t *testing.T) {
	for name, trust := range map[string]string{"no trust key": "", "no roots key": "trust: {}\n"} {
		got, err := Read(newProject(t, trust))
		if err != nil || got != nil {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

func TestRootsThatAreNotAListOfPathsAreRefused(t *testing.T) {
	for _, roots := range []string{"[]", "trust/a.pem", "[1]", "[\"\"]", "{ a: b }"} {
		_, err := Read(newProject(t, "trust:\n  roots: "+roots+"\n"))
		if err == nil || err.Error() != "autark8s.yaml: trust.roots must be a list of paths" {
			t.Errorf("%s: %v", roots, err)
		}
	}
}

// keyBlock is a private key block, written in two parts so no scanner takes the source for a key.
var keyBlock = "-----BEGIN " + "PRIVATE KEY-----\nMC4CAQAwBQYDK2VwBCIEIA==\n-----END " + "PRIVATE KEY-----\n"

// badFiles are files Read refuses, each with the one problem it names; a path ending in / is written by its test.
func badFiles(t *testing.T) []struct{ path, text, problem string } {
	root := certificate(t, "root")
	return []struct{ path, text, problem string }{
		{"trust/gone.pem", "", "trust/gone.pem: trust.roots names it, but there is no such file"},
		{"../outside.pem", "", "../outside.pem leaves the project: name it from the project's root, with no .. part"},
		{"/etc/hosts", "", "/etc/hosts leaves the project: name it from the project's root, with no .. part"},
		{"trust/link.pem", "", "trust/link.pem: resolves to "},
		{"trust/folder", "", "trust/folder: trust.roots names it, but there is no such file"},
		{"trust/key.pem", root + keyBlock, "trust/key.pem: block 2 is PRIVATE KEY, not a CERTIFICATE"},
		{"trust/not-base64.pem", "-----BEGIN CERTIFICATE-----\nnot*base64!\n-----END CERTIFICATE-----\n", "trust/not-base64.pem: block 1 is not base64"},
		{"trust/not-x509.pem", "-----BEGIN CERTIFICATE-----\nAAAA+/8=\n-----END CERTIFICATE-----\n", "trust/not-x509.pem: block 1 is not an X.509 certificate"},
		{"trust/none.pem", "subject=the root\n", "trust/none.pem: holds no PEM block"},
		{"trust/broken.pem", "  -----BEGIN CERTIFICATE-----\n" + root, "trust/broken.pem: line 1 is a BEGIN line that is not whole"},
		{"trust/no-end.pem", "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE----\n", "trust/no-end.pem: block 1 has no END line"},
		{"trust/mismatch.pem", "-----BEGIN CERTIFICATE-----\nAAAA\n-----END X509 CRL-----\n", "trust/mismatch.pem: block 1 begins as CERTIFICATE but ends otherwise"},
		{"trust/binary.pem", "\xff\xfe" + root, "trust/binary.pem is not a text file"},
	}
}

func TestABadFileIsRefusedWithItsName(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "outside.pem")
	write(t, filepath.Dir(outside), "outside.pem", certificate(t, "outside"))
	for _, f := range badFiles(t) {
		t.Run(f.path, func(t *testing.T) {
			root := newProject(t, "trust:\n  roots: [trust/good.pem, \""+f.path+"\"]\n")
			write(t, root, "trust/good.pem", certificate(t, "good"))
			switch f.path {
			case "trust/link.pem":
				if err := os.Symlink(outside, filepath.Join(root, f.path)); err != nil {
					t.Fatal(err)
				}
			case "trust/folder":
				if err := os.MkdirAll(filepath.Join(root, f.path), 0o755); err != nil {
					t.Fatal(err)
				}
			default:
				if f.text != "" {
					write(t, root, f.path, f.text)
				}
			}
			got, err := Read(root)
			if err == nil || !strings.HasPrefix(err.Error(), f.problem) || strings.Contains(err.Error(), "\n") || got != nil {
				t.Errorf("got %v, want %s", err, f.problem)
			}
			if err != nil && strings.Contains(err.Error(), "MC4CAQ") {
				t.Errorf("the key's text is in the error: %v", err)
			}
		})
	}
}

func TestASymlinkInsideTheProjectIsRead(t *testing.T) {
	cert := certificate(t, "root")
	root := newProject(t, "trust:\n  roots: [link.pem]\n")
	write(t, root, "trust/root.pem", cert)
	if err := os.Symlink("trust/root.pem", filepath.Join(root, "link.pem")); err != nil {
		t.Fatal(err)
	}
	if got, err := Read(root); err != nil || string(got) != cert {
		t.Errorf("got %v\n%s", err, got)
	}
}

func TestEveryBadFileIsNamed(t *testing.T) {
	root := newProject(t, "trust:\n  roots: [a.pem, b.pem]\n")
	write(t, root, "a.pem", "nothing\n")
	_, err := Read(root)
	if err == nil || err.Error() != "a.pem: holds no PEM block\nb.pem: trust.roots names it, but there is no such file" {
		t.Errorf("got %v", err)
	}
}

func TestInventoryPreservesPEMLinesWhileSyncChecksX509(t *testing.T) {
	root := newProject(t, "trust: {roots: [test.pem]}")
	write(t, root, "test.pem", "comment\r\n-----BEGIN CERTIFICATE-----\r\n A AA A\r\n\t\n+/8=\n-----END CERTIFICATE-----\n")
	got, err := Inventory(root, []any{"test.pem", "test.pem"})
	if err != nil || got != "-----BEGIN CERTIFICATE-----\nAAAA\n+/8=\n-----END CERTIFICATE-----\n" {
		t.Errorf("inventory: %q, %v", got, err)
	}
	if _, err := Read(root); err == nil || !strings.Contains(err.Error(), "X.509") {
		t.Error("sync accepted invalid X.509")
	}
}

func TestReadFollowsYAMLAliases(t *testing.T) {
	cert := certificate(t, "aliased")
	root := newProject(t, "x-roots: &roots [trust/root.pem]\ntrust:\n  roots: *roots\n")
	write(t, root, "trust/root.pem", cert)
	got, err := Read(root)
	if err != nil || string(got) != cert {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestBundleNamesTheFieldInMissingAndListErrors(t *testing.T) {
	const field = "certificates.issuers.corp.acme.ca_roots"
	root := t.TempDir()
	_, err := Bundle(root, field, []any{"trust/gone.pem"})
	wantMissing := "trust/gone.pem: " + field + " names it, but there is no such file"
	if err == nil || err.Error() != wantMissing {
		t.Errorf("missing: got %v, want %q", err, wantMissing)
	}
	_, err = Bundle(root, field, []any{1})
	wantList := "autark8s.yaml: " + field + " must be a list of paths"
	if err == nil || err.Error() != wantList {
		t.Errorf("bad list: got %v, want %q", err, wantList)
	}
	cert := certificate(t, "dup")
	write(t, root, "trust/dup.pem", cert)
	got, err := Bundle(root, field, []any{"trust/dup.pem", "trust/dup.pem"})
	if err != nil || string(got) != cert {
		t.Errorf("dup: got %q, %v", got, err)
	}
}
