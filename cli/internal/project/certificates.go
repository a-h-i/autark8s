// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/a-h-i/autark8s/cli/internal/check/home"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/trustroots"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

const (
	// LetsEncryptDNS01 is the default ACME DNS-01 issuer name.
	LetsEncryptDNS01 = "letsencrypt-dns01"
	// LetsEncryptProductionServer is Let's Encrypt's ACME v2 production directory URL.
	LetsEncryptProductionServer = "https://acme-v02.api.letsencrypt.org/directory"
	// ReservedIssuer is the predefined self-signed ClusterIssuer name.
	ReservedIssuer = "selfsigned"
)

// Certificates is the project's certificate issuers configuration.
type Certificates struct {
	Issuers map[string]CertificateIssuer
}

// CertificateIssuer is one named issuer mechanism.
type CertificateIssuer struct {
	ACME *ACMEIssuer
}

// ACMEIssuer configures an ACME DNS-01 issuer.
type ACMEIssuer struct {
	Server    string
	Email     string
	Challenge string
	// CABundle holds the cleaned PEM bytes read from acme.ca_roots, or nil when omitted.
	CABundle []byte
}

type certificatePatterns struct {
	server *regexp.Regexp
	email  *regexp.Regexp
}

// loadCertificatePatterns compiles $defs/acmeServer and $defs/acmeEmail from project.schema.json.
var loadCertificatePatterns = sync.OnceValues(func() (certificatePatterns, error) {
	raw, err := home.FS.ReadFile("share/schemas/project.schema.json")
	if err != nil {
		return certificatePatterns{}, err
	}
	var doc struct {
		Defs struct {
			ACMEServer struct {
				Pattern string `json:"pattern"`
			} `json:"acmeServer"`
			ACMEEmail struct {
				Pattern string `json:"pattern"`
			} `json:"acmeEmail"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return certificatePatterns{}, err
	}
	server, err := regexp.Compile(doc.Defs.ACMEServer.Pattern)
	if err != nil {
		return certificatePatterns{}, err
	}
	email, err := regexp.Compile(doc.Defs.ACMEEmail.Pattern)
	if err != nil {
		return certificatePatterns{}, err
	}
	return certificatePatterns{server: server, email: email}, nil
})

// ReadCertificates reads and validates certificates from autark8s.yaml. An omitted section returns an empty value.
func ReadCertificates(root string) (Certificates, error) {
	settings, err := openSettings(root)
	if err != nil {
		return Certificates{}, err
	}
	return ParseCertificates(os.ReadFile, root, settings)
}

// ParseCertificates is ReadCertificates for the settings, the value of the project file of the project at root, with the content of
// the files they name taken from read.
func ParseCertificates(read trustroots.Reader, root string, settings *yamledit.Node) (Certificates, error) {
	section := settings.Get("certificates")
	if !section.Exists() {
		return Certificates{}, nil
	}
	var stated any
	err := section.Decode(&stated)
	var certs Certificates
	var caRoots map[string]any
	if err == nil {
		certs, caRoots, err = parseCertificates(stated)
	}
	if err != nil {
		return Certificates{}, fmt.Errorf("%s: %w", File, err)
	}
	for _, name := range certs.Names() {
		list, ok := caRoots[name]
		if !ok {
			continue
		}
		pemBytes, err := trustroots.Bundle(read, root, "certificates.issuers."+name+".acme.ca_roots", list)
		if err != nil {
			return Certificates{}, err
		}
		certs.Issuers[name].ACME.CABundle = pemBytes
	}
	return certs, nil
}

// parseCertificates gives the issuers of the section, and the ca_roots of each that states them.
func parseCertificates(stated any) (Certificates, map[string]any, error) {
	section, ok := stated.(map[string]any)
	if !ok {
		return Certificates{}, nil, fmt.Errorf("certificates: must be a mapping")
	}
	for _, key := range slices.Sorted(maps.Keys(section)) {
		if key != "issuers" {
			return Certificates{}, nil, fmt.Errorf("certificates.%s: unknown setting", key)
		}
	}
	entries, _ := section["issuers"].(map[string]any)
	if len(entries) == 0 {
		return Certificates{}, nil, fmt.Errorf("certificates.issuers: must be a non-empty mapping")
	}
	patterns, err := loadCertificatePatterns()
	if err != nil {
		return Certificates{}, nil, err
	}
	issuers := make(map[string]CertificateIssuer, len(entries))
	caRoots := map[string]any{}
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		issuer, roots, err := parseCertificateIssuer(name, entries[name], patterns)
		if err != nil {
			return Certificates{}, nil, err
		}
		issuers[name] = issuer
		if roots != nil {
			caRoots[name] = roots
		}
	}
	return Certificates{Issuers: issuers}, caRoots, nil
}

func parseCertificateIssuer(name string, stated any, patterns certificatePatterns) (CertificateIssuer, any, error) {
	prefix := "certificates.issuers." + name
	if !dnsLabel.MatchString(name) {
		return CertificateIssuer{}, nil, fmt.Errorf("%s: an issuer name is lower-case letters, digits and dashes (1-63 characters)", prefix)
	}
	if name == ReservedIssuer {
		return CertificateIssuer{}, nil, fmt.Errorf("%s: %q is reserved for the self-signed issuer", prefix, ReservedIssuer)
	}
	mechanisms, _ := stated.(map[string]any)
	switch len(mechanisms) {
	case 0:
		return CertificateIssuer{}, nil, fmt.Errorf("%s: must declare one mechanism (acme)", prefix)
	case 1:
	default:
		return CertificateIssuer{}, nil, fmt.Errorf("%s: must declare exactly one mechanism (acme)", prefix)
	}
	fields, ok := mechanisms["acme"]
	if !ok {
		return CertificateIssuer{}, nil, fmt.Errorf("%s.%s: unknown issuer mechanism (expected acme)", prefix, slices.Collect(maps.Keys(mechanisms))[0])
	}
	acme, roots, err := parseACMEIssuer(prefix+".acme", fields, patterns)
	if err != nil {
		return CertificateIssuer{}, nil, err
	}
	return CertificateIssuer{ACME: acme}, roots, nil
}

func parseACMEIssuer(prefix string, stated any, patterns certificatePatterns) (*ACMEIssuer, any, error) {
	fields, ok := stated.(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("%s: must be a mapping", prefix)
	}
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		if key != "server" && key != "email" && key != "challenge" && key != "ca_roots" {
			return nil, nil, fmt.Errorf("%s.%s: unknown setting", prefix, key)
		}
	}
	server, ok := fields["server"].(string)
	if !ok || !patterns.server.MatchString(server) {
		return nil, nil, fmt.Errorf("%s.server: must be an https:// URL without userinfo, query, fragment, quotes, whitespace or $", prefix)
	}
	var email string
	if value, present := fields["email"]; present {
		email, ok = value.(string)
		if !ok || !patterns.email.MatchString(email) {
			return nil, nil, fmt.Errorf("%s.email: must be an email address without quotes, whitespace or $", prefix)
		}
	}
	if fields["challenge"] != "dns01" {
		return nil, nil, fmt.Errorf("%s.challenge: must be dns01", prefix)
	}
	var caRoots any
	if value, present := fields["ca_roots"]; present {
		if list, _ := value.([]any); len(list) == 0 {
			return nil, nil, fmt.Errorf("%s.ca_roots must be a list of paths", prefix)
		}
		caRoots = value
	}
	return &ACMEIssuer{Server: server, Email: email, Challenge: "dns01"}, caRoots, nil
}

// Names returns the declared issuer names in sorted order.
func (c Certificates) Names() []string {
	return slices.Sorted(maps.Keys(c.Issuers))
}

// CheckIssuer refuses a name that is neither the reserved issuer nor declared, and names those there are.
func (c Certificates) CheckIssuer(name string) error {
	if _, declared := c.Issuers[name]; declared || name == ReservedIssuer {
		return nil
	}
	there := "declares none"
	if names := c.Names(); len(names) > 0 {
		there = "declares " + strings.Join(names, ", ")
	}
	return fmt.Errorf("%s is neither %s nor declared under certificates.issuers in %s, which %s", printable.Name(name), ReservedIssuer, File, there)
}
