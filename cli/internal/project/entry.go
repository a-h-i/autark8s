// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	"gopkg.in/yaml.v3"
)

// addFluxComponents lists the components the cluster's entry lacks in its Kustomization, and says how many it added.
func addFluxComponents(path string, components []string) (int, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	var docs []*yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	for {
		var doc yaml.Node
		if err := dec.Decode(&doc); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return 0, fmt.Errorf("%s: %w", path, err)
		}
		docs = append(docs, &doc)
	}
	var spec *yaml.Node
	for _, doc := range docs {
		if len(doc.Content) == 1 && scalarOf(doc.Content[0], "kind") == "Kustomization" {
			spec = valueOf(doc.Content[0], "spec")
		}
	}
	if spec == nil || spec.Kind != yaml.MappingNode {
		return 0, fmt.Errorf("%s has no Kustomization with a spec", path)
	}
	list := valueOf(spec, "components")
	if list == nil {
		list = &yaml.Node{Kind: yaml.SequenceNode}
		spec.Content = append(spec.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "components"}, list)
	}
	if list.Kind != yaml.SequenceNode {
		return 0, fmt.Errorf("%s: spec.components is not a list", path)
	}
	added := 0
	for _, c := range components {
		has := false
		for _, item := range list.Content {
			has = has || item.Value == c
		}
		if !has {
			list.Style = 0
			list.Content = append(list.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: c})
			added++
		}
	}
	if added == 0 {
		return 0, nil
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	for _, doc := range docs {
		if err := enc.Encode(doc); err != nil {
			return 0, err
		}
	}
	if err := enc.Close(); err != nil {
		return 0, err
	}
	return added, os.WriteFile(path, out.Bytes(), 0o644)
}

// valueOf is the value of a key of a mapping, or nil.
func valueOf(m *yaml.Node, key string) *yaml.Node {
	if m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// scalarOf is the text of a key of a mapping, or empty.
func scalarOf(m *yaml.Node, key string) string {
	if v := valueOf(m, key); v != nil {
		return v.Value
	}
	return ""
}
