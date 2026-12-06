// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// Package kustomization adds entries to a kustomization.yaml that is already there.
package kustomization

import (
	"bytes"
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Entry is one entry of a list of a kustomization.yaml.
type Entry struct {
	// List is the key: resources, components or patches.
	List string
	// Value is the entry: a path, and for patches the path of the patch file.
	Value string
	// Comment is put above the entry.
	Comment string
	// Target is what a patch applies to, when its file does not say: a kind, a name and a namespace.
	Target *Target
}

// Target names the object a patch applies to.
type Target struct {
	Kind, Name, Namespace string
}

// Add adds the entries the file lacks, keeping its comments, and says how many it added.
func Add(path string, edits []Entry) (int, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return 0, fmt.Errorf("%s: %w", path, err)
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return 0, fmt.Errorf("%s is not a kustomization", path)
	}
	root := doc.Content[0]
	added := 0
	for _, e := range edits {
		list := mappingValue(root, e.List)
		if list == nil {
			list = &yaml.Node{Kind: yaml.SequenceNode}
			root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: e.List}, list)
		}
		if list.Kind != yaml.SequenceNode {
			return 0, fmt.Errorf("%s: %s is not a list", path, e.List)
		}
		if hasEntry(list, e) {
			continue
		}
		entry := &yaml.Node{Kind: yaml.ScalarNode, Value: e.Value}
		if e.List == "patches" {
			entry = &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{
				{Kind: yaml.ScalarNode, Value: "path"}, {Kind: yaml.ScalarNode, Value: e.Value},
			}}
			if e.Target != nil {
				target := &yaml.Node{Kind: yaml.MappingNode}
				for _, kv := range [][2]string{{"kind", e.Target.Kind}, {"name", e.Target.Name}, {"namespace", e.Target.Namespace}} {
					if kv[1] != "" {
						target.Content = append(target.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: kv[0]}, &yaml.Node{Kind: yaml.ScalarNode, Value: kv[1]})
					}
				}
				entry.Content = append(entry.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "target"}, target)
			}
		}
		entry.HeadComment = e.Comment
		list.Style = 0
		list.Content = append(list.Content, entry)
		added++
	}
	if added == 0 {
		return 0, nil
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return 0, err
	}
	if err := enc.Close(); err != nil {
		return 0, err
	}
	return added, os.WriteFile(path, out.Bytes(), 0o644)
}

// Has says whether the file holds every one of the entries.
func Has(path string, entries []Entry) (bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return false, fmt.Errorf("%s is not a kustomization", path)
	}
	for _, e := range entries {
		list := mappingValue(doc.Content[0], e.List)
		if list == nil || list.Kind != yaml.SequenceNode || !hasEntry(list, e) {
			return false, nil
		}
	}
	return true, nil
}

func mappingValue(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func hasEntry(list *yaml.Node, e Entry) bool {
	for _, n := range list.Content {
		switch {
		case n.Kind == yaml.ScalarNode && n.Value == e.Value:
			return true
		case n.Kind == yaml.MappingNode && e.List == "patches":
			if p := mappingValue(n, "path"); p != nil && p.Value == e.Value {
				return true
			}
		}
	}
	return false
}
