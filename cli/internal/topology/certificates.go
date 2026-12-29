// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"fmt"
	"regexp"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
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
	node := yamledit.Deref(c.certificates)
	if node == nil || node.Kind != yaml.MappingNode {
		return refuse("certificates must be a mapping with a list of issuers, as {issuers: [letsencrypt-dns01]}")
	}
	var list *yaml.Node
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i].Value
		if key == "default_issuer" {
			n := yamledit.Deref(node.Content[i+1])
			if n == nil || n.Tag != "!!str" || !issuerNamePattern.MatchString(n.Value) {
				return refuse("certificates.default_issuer must be a lower-case DNS-1123 label (1-63 characters)")
			}
			continue
		}
		if key != "issuers" {
			return refuse(fmt.Sprintf("certificates.%s: unknown setting (expected issuers or default_issuer)", key))
		}
		list = yamledit.Deref(node.Content[i+1])
	}
	if list == nil || list.Kind != yaml.SequenceNode {
		return refuse("certificates.issuers must be a list of issuer names")
	}
	seen := make(map[string]bool, len(list.Content))
	out := make([]string, 0, len(list.Content))
	for _, n := range list.Content {
		n = yamledit.Deref(n)
		if n == nil || n.Kind != yaml.ScalarNode || n.Tag != "!!str" || !issuerNamePattern.MatchString(n.Value) {
			return refuse(fmt.Sprintf("certificates.issuers: %q must be a lower-case DNS-1123 label (1-63 characters)", nodeValue(n)))
		}
		if seen[n.Value] {
			return refuse(fmt.Sprintf("certificates.issuers lists %s twice", n.Value))
		}
		seen[n.Value] = true
		out = append(out, n.Value)
	}
	slices.Sort(out)
	return out, nil
}

// ClusterIssuer resolves the default for certificates that use the cluster variable.
func (c Cluster) ClusterIssuer() (string, error) {
	names, err := c.CertificateIssuers()
	if err != nil {
		return "", err
	}
	if c.certificates != nil {
		if n := yamledit.Get(yamledit.Deref(c.certificates), "default_issuer"); n != nil {
			return yamledit.Deref(n).Value, nil
		}
	}
	if len(names) == 1 {
		return names[0], nil
	}
	return "", nil
}

func nodeValue(n *yaml.Node) string {
	if n == nil {
		return ""
	}
	return n.Value
}
