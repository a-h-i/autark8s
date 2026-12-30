// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// yaml_nodes.go holds what TenantLists reads and takes out of a YAML file whose comments it keeps.

package update

import (
	"iter"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// items are the entries of a list; none for anything else.
func items(n *yaml.Node) []*yaml.Node {
	if n = yamledit.Deref(n); n == nil || n.Kind != yaml.SequenceNode {
		return nil
	}
	return slices.Clone(n.Content)
}

// pairs are the keys of a mapping with their values; none for anything else.
func pairs(n *yaml.Node) iter.Seq2[*yaml.Node, *yaml.Node] {
	return func(yield func(key, value *yaml.Node) bool) {
		if n == nil || n.Kind != yaml.MappingNode {
			return
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			if !yield(n.Content[i], n.Content[i+1]) {
				return
			}
		}
	}
}

// first is the first key of a mapping, or nil.
func first(m *yaml.Node) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode || len(m.Content) == 0 {
		return nil
	}
	return m.Content[0]
}

// takeKey takes a key and its value out of a mapping, comments included.
func takeKey(m *yaml.Node, key string) {
	i := slices.Index(m.Content, yamledit.Key(m, key))
	m.Content = slices.Delete(m.Content, i, i+2)
}

// written is a node as YAML on one line.
func written(n *yaml.Node) string {
	if n.Kind == yaml.ScalarNode {
		return n.Value
	}
	raw, err := yamledit.Encode([]*yaml.Node{n})
	if err != nil {
		return "what can't be read"
	}
	return strings.Join(strings.Fields(string(raw)), " ")
}

// comments are the comments in the nodes, without those the starters had beside the tenants' lists.
func comments(nodes ...*yaml.Node) []string {
	var out []string
	for _, n := range nodes {
		for _, c := range []string{n.HeadComment, n.LineComment, n.FootComment} {
			if c != "" && !slices.Contains(listComments, c) {
				out = append(out, c)
			}
		}
		out = append(out, comments(n.Content...)...)
	}
	return out
}

// without is the comment without the lines a starter had there.
func without(comment, starters string) string {
	return strings.Trim(strings.Replace(comment, starters, "", 1), "\n")
}

// derivedNames are the names of Grafana's lists of the tenants.
var derivedNames = []string{entail.TenantListEnv, entail.AlertSourcesFile, entail.RuleSourcesFile}

// namesIn are the names of Grafana's lists of the tenants that the node has, in a key or in a text such as a patch written in place.
func namesIn(n *yaml.Node) []string {
	return slices.DeleteFunc(slices.Clone(derivedNames), func(name string) bool { return !mentions(n, name) })
}

func listsTenants(n *yaml.Node) bool { return len(namesIn(n)) > 0 }

func mentions(n *yaml.Node, text string) bool {
	return n.Kind == yaml.ScalarNode && strings.Contains(n.Value, text) ||
		slices.ContainsFunc(n.Content, func(c *yaml.Node) bool { return mentions(c, text) })
}

// saysNothing says whether the patch only names what it patches, and has no comment.
func saysNothing(doc *yaml.Node) bool {
	root := doc.Content[0]
	for key := range pairs(root) {
		if !slices.Contains([]string{"apiVersion", "kind", "metadata", "spec"}, key.Value) {
			return false
		}
	}
	for key := range pairs(yamledit.Get(root, "metadata")) {
		if key.Value != "name" && key.Value != "namespace" {
			return false
		}
	}
	spec := yamledit.Get(root, "spec")
	for key, value := range pairs(spec) {
		if key.Value != "values" || len(value.Content) > 0 {
			return false
		}
	}
	return len(comments(doc)) == 0
}
