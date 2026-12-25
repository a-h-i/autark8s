// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tooltest

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/siderolabs/crypto/x509"
)

// TalosCA makes a Talos CA with the options, and returns the arms of a stub sops's `case "$*" in` that print its two halves as a bundle holds them.
func TalosCA(t *testing.T, opts ...x509.Option) string {
	t.Helper()
	ca, err := x509.NewSelfSignedCertificateAuthority(append([]x509.Option{x509.Organization("talos")}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, pem := range map[string][]byte{"crt": ca.CrtPEM, "key": ca.KeyPEM} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(base64.StdEncoding.EncodeToString(pem)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return `*'["os"]["crt"]'*) cat '` + filepath.Join(dir, "crt") + `' ;; *'["os"]["key"]'*) cat '` + filepath.Join(dir, "key") + `' ;;`
}
