// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// cluster_resolvers.go holds the step that moves a cluster file's resolvers under dns.resolvers.

package update

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// ClusterResolvers moves dns.primary and dns.secondary of every topology/clusters/*.yaml under dns.resolvers, keeping
// the rest of the file as it is written.
type ClusterResolvers struct{}

// Apply edits each cluster file whose dns holds the resolvers, and refuses one whose dns holds anything else beside them.
func (ClusterResolvers) Apply(env Env) ([]string, error) {
	files, err := fs.Glob(os.DirFS(env.Root), topology.ClusterFile("", "*"))
	if err != nil {
		return nil, err
	}
	var changed []string
	for _, rel := range files {
		f := filepath.Join(env.Root, rel)
		doc, err := os.ReadFile(f)
		if err != nil {
			return changed, err
		}
		out, err := moveResolvers(doc)
		if err != nil {
			return changed, fmt.Errorf("%s: %w", rel, err)
		}
		if out == nil {
			continue
		}
		changed = append(changed, rel)
		if err := os.WriteFile(f, out, 0o644); err != nil {
			return changed, err
		}
	}
	return changed, nil
}

// moveResolvers returns doc with its dns mapping's keys under resolvers, or nil when there is nothing to move.
func moveResolvers(doc []byte) ([]byte, error) {
	docs, err := yamlDocuments(doc)
	if err != nil || len(docs) == 0 {
		return nil, err
	}
	dns := yamledit.Get(docs[0], "dns")
	if dns == nil || dns.Kind != yaml.MappingNode || yamledit.Key(dns, "resolvers") != nil {
		return nil, nil
	}
	if yamledit.Key(dns, "primary") == nil && yamledit.Key(dns, "secondary") == nil {
		return nil, nil
	}
	for i := 0; i < len(dns.Content); i += 2 {
		if k := dns.Content[i].Value; k != "primary" && k != "secondary" {
			return nil, fmt.Errorf("dns holds %s beside the resolvers: move primary and secondary under dns.resolvers by hand", k)
		}
	}
	start := lineStart(doc, dns.Line) + dns.Column - 1
	if dns.Style&yaml.FlowStyle != 0 {
		end := bytes.IndexByte(doc[start:], '}')
		// A '#' before the brace starts a comment, which holds the brace.
		if end < 0 || bytes.ContainsAny(doc[start:start+end], "\n#") {
			return nil, fmt.Errorf("line %d: dns is a flow mapping over several lines: move primary and secondary under dns.resolvers by hand", dns.Line)
		}
		end += start + 1
		return concat(doc[:start], []byte("{ resolvers: "), doc[start:end], []byte(" }"), doc[end:]), nil
	}
	end, indent, err := yamledit.EndOfMapping(doc, dns)
	if err != nil {
		return nil, err
	}
	first := lineStart(doc, dns.Content[0].Line)
	pad := strings.Repeat(" ", indent)
	lines := strings.SplitAfter(string(doc[first:end]), "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != "" {
			lines[i] = pad + l
		}
	}
	return concat(doc[:first], []byte(pad+"resolvers:\n"), []byte(strings.Join(lines, "")), doc[end:]), nil
}

// lineStart is the byte offset of the 1-based line in doc.
func lineStart(doc []byte, line int) int {
	offset := 0
	for l := 1; l < line; l++ {
		offset += bytes.IndexByte(doc[offset:], '\n') + 1
	}
	return offset
}

func concat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
