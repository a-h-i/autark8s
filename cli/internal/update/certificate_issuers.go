// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// certificate_issuers.go holds the v0.2.3 steps that move dns.acme_email to certificates.issuers.letsencrypt-dns01.

package update

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// certificateIssuersHeader updates the autark8s.yaml header comments from v0.2.1's dns.acme_email text to certificates.issuers.
var certificateIssuersHeader = RenameText{Path: projectFile, Pairs: [][2]string{
	{
		"# The project's settings. A section is optional, and keeps its built-in default when missing, except that a project with a cluster states dns.infra.zone and repo.url, and dns.acme_email for a Let's Encrypt issuer.\n",
		"# The project's settings. A section is optional, and keeps its built-in default when missing, except that a project with a cluster states dns.infra.zone and repo.url, and certificates.issuers for an ACME issuer.\n",
	},
	{
		"# dns.acme_email: the address Let's Encrypt writes to about the account and its certificates; `autark8s cluster sync` writes it to each cluster as ACME_EMAIL. Needed by a cluster with a Let's Encrypt issuer.\n",
		"",
	},
	{
		"# dns.zones.<zone>: an app zone, which a cluster's dns.app_zones names, and its provider; with a parent, `autark8s cluster sync` makes it and delegates it from the parent.\n# state.default.s3:",
		"# dns.zones.<zone>: an app zone, which a cluster's dns.app_zones names, and its provider; with a parent, `autark8s cluster sync` makes it and delegates it from the parent.\n" +
			"# certificates.issuers.<name>.acme: a named ACME DNS-01 issuer (`server`, optional `email`, `challenge: dns01`).\n# state.default.s3:",
	},
}}

// CertificateIssuers moves dns.acme_email in autark8s.yaml to certificates.issuers.letsencrypt-dns01, preserving comments.
type CertificateIssuers struct{}

// Apply migrates dns.acme_email and returns autark8s.yaml when it changed the file.
func (CertificateIssuers) Apply(env Env) ([]string, error) {
	path := filepath.Join(env.Root, projectFile)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil, nil
	}
	moved := false
	err := yamledit.Edit(path, func(docs []*yaml.Node) (bool, error) {
		if len(docs) == 0 || len(docs[0].Content) == 0 {
			return false, nil
		}
		root := docs[0].Content[0]
		if root.Kind != yaml.MappingNode {
			return false, nil
		}
		dnsIdx := mapKeyIndex(root, "dns")
		if dnsIdx < 0 {
			return false, nil
		}
		dnsKey, dnsVal := root.Content[dnsIdx], root.Content[dnsIdx+1]
		if dnsVal.Kind != yaml.MappingNode {
			return false, nil
		}
		emailIdx := mapKeyIndex(dnsVal, "acme_email")
		if emailIdx < 0 {
			return false, nil
		}
		emailKey, emailVal := dnsVal.Content[emailIdx], dnsVal.Content[emailIdx+1]
		target := yamledit.Deref(emailVal)
		if target == nil || target.Kind != yaml.ScalarNode {
			return false, fmt.Errorf("%s: dns.acme_email must be a string", projectFile)
		}
		if target.Tag == "!!null" || target.Value == "" {
			removeEmail(dnsKey, dnsVal, emailIdx)
			if len(dnsVal.Content) == 0 {
				removeEmptyDNS(docs[0], root, dnsIdx, dnsKey, dnsVal)
			}
			moved = true
			return true, nil
		}
		if target.Tag != "!!str" {
			return false, fmt.Errorf("%s: dns.acme_email must be a string", projectFile)
		}
		if yamledit.Get(root, "certificates") != nil {
			return false, fmt.Errorf("%s sets both dns.acme_email and certificates: keep one", projectFile)
		}
		removeEmail(dnsKey, dnsVal, emailIdx)
		certsKey, certsVal := buildLetsEncryptIssuer(emailKey, emailVal)
		if len(dnsVal.Content) == 0 {
			certsKey.HeadComment, certsKey.FootComment = dnsKey.HeadComment, dnsKey.FootComment
			certsKey.LineComment = joinComments(dnsKey.LineComment, dnsVal.LineComment)
			root.Content[dnsIdx], root.Content[dnsIdx+1] = certsKey, certsVal
		} else {
			root.Content = slices.Insert(root.Content, dnsIdx+2, certsKey, certsVal)
		}
		moved = true
		return true, nil
	})
	if !moved {
		return nil, err
	}
	return []string{projectFile}, err
}

func mapKeyIndex(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}
	return -1
}

// removeEmail takes acme_email out of dns, and leaves the comment that follows it in its place.
func removeEmail(dnsKey, dnsVal *yaml.Node, emailIdx int) {
	key, val := dnsVal.Content[emailIdx], dnsVal.Content[emailIdx+1]
	foot := joinComments(key.FootComment, val.FootComment)
	key.FootComment, val.FootComment = "", ""
	dnsVal.Content = slices.Delete(dnsVal.Content, emailIdx, emailIdx+2)
	switch {
	case foot == "":
	case len(dnsVal.Content) == 0:
		dnsKey.FootComment = joinComments(commentedDNS(foot), dnsKey.FootComment)
	case emailIdx > 0:
		before := dnsVal.Content[emailIdx-2]
		before.FootComment = joinComments(before.FootComment, foot)
	default:
		next := dnsVal.Content[0]
		next.HeadComment = joinComments(foot+"\n", next.HeadComment)
	}
}

// commentedDNS puts a comment from inside dns below a commented-out dns, as its settings mean nothing elsewhere.
func commentedDNS(comment string) string {
	return "# dns:\n" + strings.ReplaceAll("\n"+comment, "\n#", "\n#  ")[1:]
}

func removeEmptyDNS(doc, root *yaml.Node, dnsIdx int, dnsKey, dnsVal *yaml.Node) {
	head := joinComments(dnsKey.HeadComment, joinComments(dnsKey.LineComment, dnsVal.LineComment))
	if dnsKey.FootComment != "" {
		head = joinComments(head, dnsKey.FootComment+"\n")
	}
	root.Content = slices.Delete(root.Content, dnsIdx, dnsIdx+2)
	if head == "" {
		return
	}
	if len(root.Content) == 0 {
		doc.HeadComment = joinComments(head, doc.HeadComment)
		return
	}
	if dnsIdx == len(root.Content) {
		last := root.Content[dnsIdx-2]
		last.FootComment = joinComments(last.FootComment, head)
		return
	}
	root.Content[dnsIdx].HeadComment = joinComments(head, root.Content[dnsIdx].HeadComment)
}

func joinComments(first, second string) string {
	switch {
	case first == "":
		return second
	case second == "":
		return first
	default:
		return first + "\n" + second
	}
}

func buildLetsEncryptIssuer(emailKey, emailVal *yaml.Node) (*yaml.Node, *yaml.Node) {
	str := func(v string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v} }
	newEmailKey := str("email")
	newEmailKey.HeadComment = emailKey.HeadComment
	acme := &yaml.Node{
		Kind: yaml.MappingNode,
		Content: []*yaml.Node{
			str("server"), str(project.LetsEncryptProductionServer),
			newEmailKey, emailVal,
			str("challenge"), str("dns01"),
		},
	}
	issuer := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{str("acme"), acme}}
	issuers := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{str(project.LetsEncryptDNS01), issuer}}
	certs := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{str("issuers"), issuers}}
	return str("certificates"), certs
}
