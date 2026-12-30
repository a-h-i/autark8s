// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package trustroots

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/trustroots/trustrootstest"
)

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

// read is the Bundle of trust.roots in the project's autark8s.yaml.
func read(root string) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Join(root, "autark8s.yaml"))
	if err != nil {
		return nil, err
	}
	var file struct{ Trust struct{ Roots any } }
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return nil, err
	}
	return Bundle(os.ReadFile, root, "trust.roots", file.Trust.Roots)
}

// newProject is a project whose autark8s.yaml has the trust block, else none.
func newProject(t *testing.T, trust string) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, "autark8s.yaml", "repo: { url: ssh://git@git.example.com/o/p }\n"+trust)
	return root
}

func TestTwoFilesGiveTheirCertificatesInOrder(t *testing.T) {
	a, b, c := trustrootstest.Certificate(t, "a"), trustrootstest.Certificate(t, "b"), trustrootstest.Certificate(t, "c")
	root := newProject(t, "trust:\n  roots: [trust/b.pem, trust/ac.pem, trust/b.pem]\n")
	write(t, root, "trust/b.pem", "Subject: b\r\n"+strings.ReplaceAll(b, "\n", "\r\n"))
	write(t, root, "trust/ac.pem", a+"between\n"+c)
	got, err := read(root)
	if err != nil || string(got) != b+a+c {
		t.Errorf("got %v\n%s", err, got)
	}
}

func TestNoTrustKeyGivesNone(t *testing.T) {
	for name, trust := range map[string]string{"no trust key": "", "no roots key": "trust: {}\n"} {
		got, err := read(newProject(t, trust))
		if err != nil || got != nil {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

func TestRootsThatAreNotAListOfPathsAreRefused(t *testing.T) {
	for _, roots := range []string{"[]", "trust/a.pem", "[1]", "[\"\"]", "{ a: b }"} {
		_, err := read(newProject(t, "trust:\n  roots: "+roots+"\n"))
		if err == nil || err.Error() != "autark8s.yaml: trust.roots must be a list of paths" {
			t.Errorf("%s: %v", roots, err)
		}
	}
}

// keyBlock is a private key block, written in two parts so no scanner takes the source for a key.
var keyBlock = "-----BEGIN " + "PRIVATE KEY-----\nMC4CAQAwBQYDK2VwBCIEIA==\n-----END " + "PRIVATE KEY-----\n"

// badFiles are files Read refuses, each with the one problem it names; a path ending in / is written by its test.
func badFiles(t *testing.T) []struct{ path, text, problem string } {
	root := trustrootstest.Certificate(t, "root")
	return []struct{ path, text, problem string }{
		{"trust/gone.pem", "", "trust/gone.pem: trust.roots names it, but there is no such file"},
		{"../outside.pem", "", "../outside.pem leaves the project: name it from the project's root, with no .. part"},
		{"/etc/hosts", "", "/etc/hosts leaves the project: name it from the project's root, with no .. part"},
		{"trust/link.pem", "", "trust/link.pem: resolves to "},
		{"trust/folder", "", "trust/folder: trust.roots names it, but there is no such file"},
		{"trust/key.pem", root + keyBlock, "trust/key.pem: block 2 is PRIVATE KEY, not a CERTIFICATE"},
		{"trust/not-base64.pem", "-----BEGIN CERTIFICATE-----\nnot*base64!\n-----END CERTIFICATE-----\n", "trust/not-base64.pem: block 1 is not base64"},
		{"trust/cut-short.pem", "-----BEGIN CERTIFICATE-----\nAAA\n-----END CERTIFICATE-----\n", "trust/cut-short.pem: block 1 is not base64"},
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
	write(t, filepath.Dir(outside), "outside.pem", trustrootstest.Certificate(t, "outside"))
	for _, f := range badFiles(t) {
		t.Run(f.path, func(t *testing.T) {
			root := newProject(t, "trust:\n  roots: [trust/good.pem, \""+f.path+"\"]\n")
			write(t, root, "trust/good.pem", trustrootstest.Certificate(t, "good"))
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
			got, err := read(root)
			if err == nil || !strings.HasPrefix(err.Error(), f.problem) || strings.Contains(err.Error(), "\n") || got != nil {
				t.Errorf("got %v, want %s", err, f.problem)
			}
			if err != nil && strings.Contains(err.Error(), "MC4CAQ") {
				t.Errorf("the key's text is in the error: %v", err)
			}
		})
	}
}

func TestASymlinkToAFolderWhoseNameStartsWithTheProjectsIsRefused(t *testing.T) {
	root := newProject(t, "trust:\n  roots: [link.pem]\n")
	beside := root + "-other"
	t.Cleanup(func() { os.RemoveAll(beside) })
	write(t, beside, "root.pem", trustrootstest.Certificate(t, "root"))
	if err := os.Symlink(filepath.Join(beside, "root.pem"), filepath.Join(root, "link.pem")); err != nil {
		t.Fatal(err)
	}
	if got, err := read(root); err == nil || !strings.HasPrefix(err.Error(), "link.pem: resolves to ") || got != nil {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestASymlinkInsideTheProjectIsRead(t *testing.T) {
	cert := trustrootstest.Certificate(t, "root")
	root := newProject(t, "trust:\n  roots: [link.pem]\n")
	write(t, root, "trust/root.pem", cert)
	if err := os.Symlink("trust/root.pem", filepath.Join(root, "link.pem")); err != nil {
		t.Fatal(err)
	}
	if got, err := read(root); err != nil || string(got) != cert {
		t.Errorf("got %v\n%s", err, got)
	}
}

func TestEveryBadFileIsNamed(t *testing.T) {
	root := newProject(t, "trust:\n  roots: [a.pem, b.pem]\n")
	write(t, root, "a.pem", "nothing\n")
	_, err := read(root)
	if err == nil || err.Error() != "a.pem: holds no PEM block\nb.pem: trust.roots names it, but there is no such file" {
		t.Errorf("got %v", err)
	}
}

func TestInventoryPreservesPEMLinesWhileSyncChecksX509(t *testing.T) {
	root := newProject(t, "trust: {roots: [test.pem]}")
	write(t, root, "test.pem", "comment\r\n-----BEGIN CERTIFICATE-----\r\n A AA A\r\n\t\n+/8=\n-----END CERTIFICATE-----\n")
	got, err := Inventory(os.ReadFile, root, []any{"test.pem", "test.pem"})
	if err != nil || got != "-----BEGIN CERTIFICATE-----\nAAAA\n+/8=\n-----END CERTIFICATE-----\n" {
		t.Errorf("inventory: %q, %v", got, err)
	}
	if _, err := read(root); err == nil || !strings.Contains(err.Error(), "X.509") {
		t.Error("sync accepted invalid X.509")
	}
}

func TestReadFollowsYAMLAliases(t *testing.T) {
	cert := trustrootstest.Certificate(t, "aliased")
	root := newProject(t, "x-roots: &roots [trust/root.pem]\ntrust:\n  roots: *roots\n")
	write(t, root, "trust/root.pem", cert)
	got, err := read(root)
	if err != nil || string(got) != cert {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestBundleNamesTheFieldInMissingAndListErrors(t *testing.T) {
	const field = "certificates.issuers.corp.acme.ca_roots"
	root := t.TempDir()
	_, err := Bundle(os.ReadFile, root, field, []any{"trust/gone.pem"})
	wantMissing := "trust/gone.pem: " + field + " names it, but there is no such file"
	if err == nil || err.Error() != wantMissing {
		t.Errorf("missing: got %v, want %q", err, wantMissing)
	}
	_, err = Bundle(os.ReadFile, root, field, []any{1})
	wantList := "autark8s.yaml: " + field + " must be a list of paths"
	if err == nil || err.Error() != wantList {
		t.Errorf("bad list: got %v, want %q", err, wantList)
	}
	cert := trustrootstest.Certificate(t, "dup")
	write(t, root, "trust/dup.pem", cert)
	got, err := Bundle(os.ReadFile, root, field, []any{"trust/dup.pem", "trust/dup.pem"})
	if err != nil || string(got) != cert {
		t.Errorf("dup: got %q, %v", got, err)
	}
}
