// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// Package kustomization adds entries to a kustomization.yaml that is already there.
package kustomization

import (
	"fmt"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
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
	added := 0
	err := yamledit.Edit(path, func(docs []*yaml.Node) (bool, error) {
		root, err := kustomizationRoot(path, docs)
		if err != nil {
			return false, err
		}
		for _, e := range edits {
			list, err := yamledit.EnsureSeq(root, e.List)
			if err != nil {
				return false, fmt.Errorf("%s: %w", path, err)
			}
			if hasEntry(list, e) {
				continue
			}
			list.Style = 0
			list.Content = append(list.Content, newEntry(e))
			added++
		}
		return added > 0, nil
	})
	return added, err
}

// newEntry is the node of e, with its comment above it.
func newEntry(e Entry) *yaml.Node {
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
	return entry
}

// kustomizationRoot is the mapping of the file's one document.
func kustomizationRoot(path string, docs []*yaml.Node) (*yaml.Node, error) {
	if len(docs) != 1 || len(docs[0].Content) != 1 || docs[0].Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s is not a kustomization", path)
	}
	return docs[0].Content[0], nil
}

// Has says whether the file holds every one of the entries.
func Has(path string, entries []Entry) (bool, error) {
	docs, err := yamledit.Read(path)
	if err != nil {
		return false, err
	}
	root, err := kustomizationRoot(path, docs)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		list := yamledit.Get(root, e.List)
		if list == nil || list.Kind != yaml.SequenceNode || !hasEntry(list, e) {
			return false, nil
		}
	}
	return true, nil
}

// Values returns the entries of the kustomization's list: for patches, the paths of their files.
func Values(path, list string) ([]string, error) {
	docs, err := yamledit.Read(path)
	if err != nil {
		return nil, err
	}
	root, err := kustomizationRoot(path, docs)
	if err != nil {
		return nil, err
	}
	seq := yamledit.Get(root, list)
	if seq == nil {
		return nil, nil
	}
	var values []string
	for _, n := range seq.Content {
		if n.Kind == yaml.MappingNode {
			n = yamledit.Get(n, "path")
		}
		if n != nil && n.Kind == yaml.ScalarNode {
			values = append(values, n.Value)
		}
	}
	return values, nil
}

func hasEntry(list *yaml.Node, e Entry) bool {
	for _, n := range list.Content {
		switch {
		case n.Kind == yaml.ScalarNode && n.Value == e.Value:
			return true
		case n.Kind == yaml.MappingNode && e.List == "patches":
			if p := yamledit.Get(n, "path"); p != nil && p.Value == e.Value {
				return true
			}
		}
	}
	return false
}
