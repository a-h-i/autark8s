// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"slices"
	"strings"
	"testing"
)

func TestAClustersCertificateIssuers(t *testing.T) {
	t.Parallel()
	for text, tc := range map[string]struct {
		want   []string
		stated bool
	}{
		"":                              {want: nil, stated: false},
		"certificates: { issuers: [] }": {want: []string{}, stated: true},
		"certificates: { issuers: [], default_issuer: company-ca }": {want: []string{}, stated: true},
		"certificates: { issuers: [selfsigned] }":                   {want: []string{"selfsigned"}, stated: true},
		"certificates: { issuers: [z-ca, a-ca, selfsigned] }":       {want: []string{"a-ca", "selfsigned", "z-ca"}, stated: true},
	} {
		c, err := ParseCluster("topology/clusters/ci.yaml", []byte("name: ci\n"+text))
		if err != nil {
			t.Fatal(err)
		}
		if c.StatesCertificates() != tc.stated {
			t.Errorf("%q StatesCertificates() = %v, want %v", text, c.StatesCertificates(), tc.stated)
		}
		if got, err := c.CertificateIssuers(); err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("%q gives %v, %v; want %v", text, got, err, tc.want)
		}
	}
}

func TestAMalformedListOfCertificateIssuersIsRefused(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"certificates:":    "certificates",
		"certificates: []": "certificates",
		"certificates: {}": "certificates.issuers",
		"certificates: { issuers: [], default_issuer: Bad }":  "certificates.default_issuer",
		"certificates: { issuers: [], default_issuer: 123 }":  "certificates.default_issuer",
		"certificates: { issuers: }":                          "certificates.issuers",
		"certificates: { issuers: selfsigned }":               "certificates.issuers",
		"certificates: { issuer: [selfsigned] }":              "certificates.issuer",
		"certificates: { issuers: [selfsigned], x: y }":       "certificates.x",
		"certificates: { issuers: [Bad] }":                    `"Bad"`,
		"certificates: { issuers: [123] }":                    `"123"`,
		"certificates: { issuers: [selfsigned, selfsigned] }": "twice",
	} {
		c, err := ParseCluster("topology/clusters/ci.yaml", []byte("name: ci\n"+text))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := c.CertificateIssuers(); err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "ci.yaml") {
			t.Errorf("%q gives %v, %v; want a refusal naming ci.yaml and %s", text, got, err, want)
		}
	}
}

func TestClusterIssuer(t *testing.T) {
	t.Parallel()
	for settings, want := range map[string]string{
		"issuers: []":                                                   "",
		"issuers: [selfsigned]":                                         "selfsigned",
		"issuers: [selfsigned, company-ca]":                             "",
		"issuers: [], default_issuer: custom":                           "custom",
		"issuers: [selfsigned], default_issuer: custom":                 "custom",
		"issuers: [selfsigned, company-ca], default_issuer: company-ca": "company-ca",
	} {
		c, err := ParseCluster("ci.yaml", []byte("name: ci\ncertificates: {"+settings+"}\n"))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := c.ClusterIssuer(); err != nil || got != want {
			t.Errorf("%s gives %q, %v, want %q", settings, got, err, want)
		}
	}
}
