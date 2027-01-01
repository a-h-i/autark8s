// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// Package kustomization adds and removes entries of a kustomization.yaml that is already there.
package kustomization

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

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

// AddText is Add for raw, the content of the file at path: it returns the new content, or raw when no entry is missing.
func AddText(path string, raw []byte, entries []Entry) ([]byte, error) {
	docs, root, err := parse(path, raw)
	if err != nil {
		return nil, err
	}
	if added, err := AddTo(root, path, entries); err != nil || added == 0 {
		return raw, err
	}
	return yamledit.Encode(docs)
}

func parse(path string, raw []byte) ([]*yaml.Node, *yaml.Node, error) {
	docs, err := yamledit.Decode(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	root, err := kustomizationRoot(path, docs)
	return docs, root, err
}

// listOf is the list the entry goes in, made when the file lacks it.
func listOf(root *yaml.Node, path string, e Entry) (*yaml.Node, error) {
	list, err := yamledit.EnsureSeq(root, e.List)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return list, nil
}

// Add adds the entries the file lacks, keeping its comments, and says how many it added.
func Add(path string, edits []Entry) (int, error) {
	added := 0
	err := yamledit.Edit(path, func(docs []*yaml.Node) (bool, error) {
		root, err := kustomizationRoot(path, docs)
		if err != nil {
			return false, err
		}
		added, err = AddTo(root, path, edits)
		return added > 0, err
	})
	return added, err
}

// AddTo is Add for the kustomization root, read from the file at path.
func AddTo(root *yaml.Node, path string, edits []Entry) (int, error) {
	added := 0
	for _, e := range edits {
		list, err := listOf(root, path, e)
		if err != nil {
			return added, err
		}
		if hasEntry(list, e) {
			continue
		}
		list.Style = 0
		list.Content = append(list.Content, newEntry(e))
		added++
	}
	return added, nil
}

// RemoveText is Remove for raw, the content of the file at path: it returns the new content, or raw when no entry is there.
func RemoveText(path string, raw []byte, entries ...Entry) ([]byte, error) {
	docs, root, err := parse(path, raw)
	if err != nil {
		return nil, err
	}
	if !RemoveFrom(root, entries...) {
		return raw, nil
	}
	return yamledit.Encode(docs)
}

// Remove takes the entries out of their lists, in one write: each with its comment, and a list's key once the list is empty.
func Remove(file string, entries ...Entry) error {
	return yamledit.Edit(file, func(docs []*yaml.Node) (bool, error) {
		root, err := kustomizationRoot(file, docs)
		if err != nil {
			return false, err
		}
		return RemoveFrom(root, entries...), nil
	})
}

// RemoveFrom is Remove for the kustomization root, and says whether it took anything out.
func RemoveFrom(root *yaml.Node, entries ...Entry) bool {
	changed := false
	for _, e := range entries {
		if removeEntry(root, e) {
			changed = true
		}
	}
	return changed
}

func removeEntry(root *yaml.Node, e Entry) bool {
	list := yamledit.Get(root, e.List)
	if list == nil || list.Kind != yaml.SequenceNode {
		return false
	}
	before := len(list.Content)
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
	list.Content = kept
	if len(kept) > 0 {
		if len(left) > 0 {
			kept[0].HeadComment = joinComments(append(left, kept[0].HeadComment)...)
		}
		return len(kept) < before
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
	return len(kept) < before
}

// Replace is ReplaceText for the file at path.
func Replace(path, list, old, value string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text, err := ReplaceText(path, raw, list, old, value)
	if err != nil || bytes.Equal(text, raw) {
		return err
	}
	return os.WriteFile(path, text, 0o644)
}

// ReplaceText puts the path value in the place of old in the list of raw, the content of the file at path, with the comments of
// old, or adds it when old is not there. A list that has both loses old.
func ReplaceText(path string, raw []byte, list, old, value string) ([]byte, error) {
	was, is := Entry{List: list, Value: old}, Entry{List: list, Value: value}
	docs, root, err := parse(path, raw)
	if err != nil {
		return nil, err
	}
	seq := yamledit.Get(root, list)
	switch {
	case seq != nil && hasEntry(seq, is):
		return RemoveText(path, raw, was)
	case seq == nil || !hasEntry(seq, was):
		return AddText(path, raw, []Entry{is})
	}
	for _, n := range seq.Content {
		if matches(n, was) {
			n.Value = value
			break
		}
	}
	return yamledit.Encode(docs)
}

// File is the kustomization in folder, under whichever name kustomize reads it by; kustomization.yaml when there is none.
func File(folder string) string {
	for _, name := range []string{"kustomization.yaml", "kustomization.yml", "Kustomization"} {
		file := filepath.Join(folder, name)
		if info, err := os.Stat(file); err == nil && !info.IsDir() {
			return file
		}
	}
	return filepath.Join(folder, "kustomization.yaml")
}

// Reaches says whether the kustomization in folder, or a folder of its own that it takes in, lists the platform's part, such
// as controllers/alloy. Entries named in skip are not followed.
func Reaches(folder, part string, skip ...string) (bool, error) {
	is := func(entry string) bool { return strings.HasSuffix("/"+entry, "/autark8s/"+part) }
	return reaches(folder, is, skip, map[string]bool{})
}

// ReachesInto is Reaches for the platform's part or anything below it.
func ReachesInto(folder, part string, skip ...string) (bool, error) {
	is := func(entry string) bool { return strings.Contains("/"+entry+"/", "/autark8s/"+part+"/") }
	return reaches(folder, is, skip, map[string]bool{})
}

// Folders are folder and every folder of the project's own that its kustomization takes in, sorted.
func Folders(folder string) ([]string, error) {
	seen := map[string]bool{}
	_, err := reaches(folder, func(string) bool { return false }, nil, seen)
	return slices.Sorted(maps.Keys(seen)), err
}

func reaches(folder string, is func(entry string) bool, skip []string, seen map[string]bool) (bool, error) {
	if folder = filepath.Clean(folder); seen[folder] {
		return false, nil
	}
	seen[folder] = true
	file := File(folder)
	// kustomize reads the older bases as resources.
	for _, list := range []string{"resources", "bases", "components"} {
		values, err := Values(file, list)
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		} else if err != nil {
			return false, err
		}
		for _, v := range values {
			v = path.Clean(v)
			if is(v) {
				return true, nil
			}
			if slices.Contains(skip, v) || strings.Contains("/"+v, "/autark8s/") {
				continue
			}
			if info, err := os.Stat(filepath.Join(folder, v)); err != nil || !info.IsDir() {
				continue
			}
			if there, err := reaches(filepath.Join(folder, v), is, skip, seen); err != nil || there {
				return there, err
			}
		}
	}
	return false, nil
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
	raw, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	return HasText(path, raw, entries)
}

// HasText is Has for raw, the content of the file at path.
func HasText(path string, raw []byte, entries []Entry) (bool, error) {
	_, root, err := parse(path, raw)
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
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ValuesText(path, raw, list)
}

// ValuesText is Values for raw, the content of the file at path.
func ValuesText(path string, raw []byte, list string) ([]string, error) {
	_, root, err := parse(path, raw)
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
