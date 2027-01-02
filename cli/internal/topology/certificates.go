// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/printable"
)

var issuerNamePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// StatesCertificates says whether the cluster's topology file has a certificates block, an empty list included.
func (c Cluster) StatesCertificates() bool { return c.certificates != nil }

// CertificateIssuers are the sorted issuer names under certificates.issuers in the cluster's topology file, or nil when omitted.
// It refuses malformed shapes, non-string entries, invalid DNS-1123 labels, and duplicates.
func (c Cluster) CertificateIssuers() ([]string, error) {
	if c.certificates == nil {
		return nil, nil
	}
	refuse := func(what string) ([]string, error) {
		return nil, fmt.Errorf("%s: %s", c.path, what)
	}
	var stated map[string]any
	if err := c.certificates.Decode(&stated); err != nil || stated == nil {
		return refuse("certificates must be a mapping with a list of issuers, as {issuers: [letsencrypt-dns01]}")
	}
	for _, key := range slices.Sorted(maps.Keys(stated)) {
		if key != "issuers" && key != "default_issuer" {
			return refuse(fmt.Sprintf("certificates.%s: unknown setting (expected issuers or default_issuer)", key))
		}
	}
	if issuer, ok := stated["default_issuer"]; ok && !isIssuerName(issuer) {
		return refuse("certificates.default_issuer must be a lower-case DNS-1123 label (1-63 characters)")
	}
	list, isList := stated["issuers"].([]any)
	if !isList {
		return refuse("certificates.issuers must be a list of issuer names")
	}
	seen := make(map[string]bool, len(list))
	out := make([]string, 0, len(list))
	for _, item := range list {
		if !isIssuerName(item) {
			return refuse(fmt.Sprintf("certificates.issuers: %q must be a lower-case DNS-1123 label (1-63 characters)", fmt.Sprint(item)))
		}
		name := item.(string)
		if seen[name] {
			return refuse(fmt.Sprintf("certificates.issuers lists %s twice", name))
		}
		seen[name] = true
		out = append(out, name)
	}
	slices.Sort(out)
	return out, nil
}

// StatedIssuer is certificates.default_issuer, or "" when the file states none.
func (c Cluster) StatedIssuer() string {
	if c.certificates == nil {
		return ""
	}
	issuer, _ := c.certificates.Get("default_issuer").Text()
	return issuer
}

// CheckIssuerName refuses what can't be the name of an issuer.
func CheckIssuerName(name string) error {
	if !isIssuerName(name) {
		return fmt.Errorf("%s is no name of an issuer: it is lower-case letters, digits and dashes (1-63 characters)", printable.Name(name))
	}
	return nil
}

// ClusterIssuer resolves the default for certificates that use the cluster variable.
func (c Cluster) ClusterIssuer() (string, error) {
	names, err := c.CertificateIssuers()
	if err != nil {
		return "", err
	}
	if stated := c.StatedIssuer(); stated != "" {
		return stated, nil
	}
	if len(names) == 1 {
		return names[0], nil
	}
	return "", nil
}

func isIssuerName(value any) bool {
	name, isText := value.(string)
	return isText && issuerNamePattern.MatchString(name)
}
