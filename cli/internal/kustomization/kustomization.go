// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// Package kustomization adds and removes entries of a kustomization.yaml that is already there.
package kustomization

import (
	"fmt"
	"path"
	"slices"
	"strings"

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

// Remove takes out each entry of a list that is e, with its comment, and the list's key once the list is empty.
func Remove(file string, e Entry) error {
	return yamledit.Edit(file, func(docs []*yaml.Node) (bool, error) {
		root, err := kustomizationRoot(file, docs)
		if err != nil {
			return false, err
		}
		list := yamledit.Get(root, e.List)
		if list == nil || list.Kind != yaml.SequenceNode {
			return false, nil
		}
		kept := list.Content[:0]
		var left []string
		for _, n := range list.Content {
			switch {
			case !matches(n, e):
				kept = append(kept, n)
			case len(kept) > 0:
				kept[len(kept)-1].FootComment = joinComments(kept[len(kept)-1].FootComment, n.FootComment)
			default:
				left = append(left, n.FootComment)
			}
		}
		changed := len(kept) < len(list.Content)
		list.Content = kept
		if len(kept) > 0 {
			if len(left) > 0 {
				kept[0].HeadComment = joinComments(append(left, kept[0].HeadComment)...)
			}
			return changed, nil
		}
		for i := 0; i+1 < len(root.Content); i += 2 {
			if root.Content[i+1] != list {
				continue
			}
			comment := joinComments(append([]string{root.Content[i].HeadComment}, left...)...)
			root.Content = append(root.Content[:i], root.Content[i+2:]...)
			switch {
			case comment == "":
			case i < len(root.Content):
				root.Content[i].HeadComment = joinComments(comment, root.Content[i].HeadComment)
			case i > 0:
				root.Content[i-1].FootComment = joinComments(root.Content[i-1].FootComment, comment)
			}
			break
		}
		return changed, nil
	})
}

// joinComments joins the comments that are not empty, one per line.
func joinComments(comments ...string) string {
	return strings.Join(slices.DeleteFunc(comments, func(c string) bool { return c == "" }), "\n")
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
	return slices.ContainsFunc(list.Content, func(n *yaml.Node) bool { return matches(n, e) })
}

// matches says whether the list's node n is the entry e, as paths.
func matches(n *yaml.Node, e Entry) bool {
	if n.Kind == yaml.MappingNode && e.List == "patches" {
		n = yamledit.Get(n, "path")
	}
	return n != nil && n.Kind == yaml.ScalarNode && path.Clean(n.Value) == path.Clean(e.Value)
}
