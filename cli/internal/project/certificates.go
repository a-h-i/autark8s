// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/check/home"
	"github.com/a-h-i/autark8s/cli/internal/trustroots"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

const (
	// LetsEncryptDNS01 is the default ACME DNS-01 issuer name.
	LetsEncryptDNS01 = "letsencrypt-dns01"
	// LetsEncryptProductionServer is Let's Encrypt's ACME v2 production directory URL.
	LetsEncryptProductionServer = "https://acme-v02.api.letsencrypt.org/directory"
	// ReservedIssuer is the ClusterIssuer name used by configs/selfsigned-issuer.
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
	// caRoots is acme.ca_roots as the file has it, or nil when omitted.
	caRoots any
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
	raw, err := os.ReadFile(filepath.Join(root, File))
	if err != nil {
		return Certificates{}, err
	}
	docs, err := yamledit.Decode(raw)
	if err != nil {
		return Certificates{}, fmt.Errorf("%s: %w", filepath.Join(root, File), err)
	}
	if len(docs) == 0 || len(docs[0].Content) == 0 {
		return Certificates{}, nil
	}
	certsNode := yamledit.Get(docs[0].Content[0], "certificates")
	if certsNode == nil {
		return Certificates{}, nil
	}
	certs, err := parseCertificates(certsNode)
	if err != nil {
		return Certificates{}, fmt.Errorf("%s: %w", File, err)
	}
	for _, name := range certs.Names() {
		acme := certs.Issuers[name].ACME
		acme.CABundle, err = trustroots.Bundle(root, "certificates.issuers."+name+".acme.ca_roots", acme.caRoots)
		if err != nil {
			return Certificates{}, err
		}
	}
	return certs, nil
}

func parseCertificates(node *yaml.Node) (Certificates, error) {
	node = yamledit.Deref(node)
	if node == nil || node.Kind != yaml.MappingNode {
		return Certificates{}, fmt.Errorf("certificates: must be a mapping")
	}
	var issuersNode *yaml.Node
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i].Value
		if key != "issuers" {
			return Certificates{}, fmt.Errorf("certificates.%s: unknown setting", key)
		}
		issuersNode = yamledit.Deref(node.Content[i+1])
	}
	if issuersNode == nil || issuersNode.Kind != yaml.MappingNode || len(issuersNode.Content) == 0 {
		return Certificates{}, fmt.Errorf("certificates.issuers: must be a non-empty mapping")
	}
	patterns, err := loadCertificatePatterns()
	if err != nil {
		return Certificates{}, err
	}
	issuers := make(map[string]CertificateIssuer, len(issuersNode.Content)/2)
	for i := 0; i+1 < len(issuersNode.Content); i += 2 {
		name := issuersNode.Content[i].Value
		issuer, err := parseCertificateIssuer(name, issuersNode.Content[i+1], patterns)
		if err != nil {
			return Certificates{}, err
		}
		issuers[name] = issuer
	}
	return Certificates{Issuers: issuers}, nil
}

func parseCertificateIssuer(name string, node *yaml.Node, patterns certificatePatterns) (CertificateIssuer, error) {
	prefix := "certificates.issuers." + name
	if !dnsLabel.MatchString(name) {
		return CertificateIssuer{}, fmt.Errorf("%s: an issuer name is lower-case letters, digits and dashes (1-63 characters)", prefix)
	}
	if name == ReservedIssuer {
		return CertificateIssuer{}, fmt.Errorf("%s: %q is reserved for the self-signed issuer", prefix, ReservedIssuer)
	}
	node = yamledit.Deref(node)
	if node == nil || node.Kind != yaml.MappingNode || len(node.Content) == 0 {
		return CertificateIssuer{}, fmt.Errorf("%s: must declare one mechanism (acme)", prefix)
	}
	if len(node.Content) != 2 {
		return CertificateIssuer{}, fmt.Errorf("%s: must declare exactly one mechanism (acme)", prefix)
	}
	mech := node.Content[0].Value
	if mech != "acme" {
		return CertificateIssuer{}, fmt.Errorf("%s.%s: unknown issuer mechanism (expected acme)", prefix, mech)
	}
	acme, err := parseACMEIssuer(prefix+".acme", node.Content[1], patterns)
	if err != nil {
		return CertificateIssuer{}, err
	}
	return CertificateIssuer{ACME: acme}, nil
}

func parseACMEIssuer(prefix string, node *yaml.Node, patterns certificatePatterns) (*ACMEIssuer, error) {
	node = yamledit.Deref(node)
	if node == nil || node.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s: must be a mapping", prefix)
	}
	fields := map[string]*yaml.Node{}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i].Value
		if key != "server" && key != "email" && key != "challenge" && key != "ca_roots" {
			return nil, fmt.Errorf("%s.%s: unknown setting", prefix, key)
		}
		fields[key] = node.Content[i+1]
	}
	server, ok := stringScalar(fields["server"])
	if !ok || !patterns.server.MatchString(server) {
		return nil, fmt.Errorf("%s.server: must be an https:// URL without userinfo, query, fragment, quotes, whitespace or $", prefix)
	}
	var email string
	if node, present := fields["email"]; present {
		var ok bool
		email, ok = stringScalar(node)
		if !ok || !patterns.email.MatchString(email) {
			return nil, fmt.Errorf("%s.email: must be an email address without quotes, whitespace or $", prefix)
		}
	}
	challenge, ok := stringScalar(fields["challenge"])
	if !ok || challenge != "dns01" {
		return nil, fmt.Errorf("%s.challenge: must be dns01", prefix)
	}
	var caRoots any
	if node, present := fields["ca_roots"]; present {
		node = yamledit.Deref(node)
		if node == nil || node.Kind != yaml.SequenceNode || len(node.Content) == 0 {
			return nil, fmt.Errorf("%s.ca_roots must be a list of paths", prefix)
		}
		if err := node.Decode(&caRoots); err != nil {
			return nil, fmt.Errorf("%s.ca_roots: %w", prefix, err)
		}
	}
	return &ACMEIssuer{Server: server, Email: email, Challenge: challenge, caRoots: caRoots}, nil
}

func stringScalar(node *yaml.Node) (string, bool) {
	node = yamledit.Deref(node)
	if node == nil || node.Kind != yaml.ScalarNode || node.Tag != "!!str" {
		return "", false
	}
	return node.Value, true
}

// Names returns the declared issuer names in sorted order.
func (c Certificates) Names() []string {
	return slices.Sorted(maps.Keys(c.Issuers))
}
