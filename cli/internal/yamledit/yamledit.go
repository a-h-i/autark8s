// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package yamledit reads, changes and writes YAML: a File holds data, and the node functions move values with their comments and read old projects.
package yamledit

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"unicode/utf8"

	"go.yaml.in/yaml/v4"
)

// Edit lets change move values with their comments in the documents of an old project's file at path, and writes them back when it says it changed something.
func Edit(path string, change func(docs []*yaml.Node) (changed bool, err error)) error {
	docs, err := Read(path)
	if err != nil {
		return err
	}
	if changed, err := change(docs); err != nil || !changed {
		return err
	}
	out, err := Encode(docs)
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, 0o644)
}

// Encode writes documents whose values moved with their comments, and checks that they read back the same, unless they hold what Parse refuses in an old project.
func Encode(docs []*yaml.Node) ([]byte, error) {
	text, err := dump(docs)
	if err != nil {
		return nil, err
	}
	f := &File{docs: docs}
	if _, err := f.data(); err == nil {
		err = f.readsBack(text)
		return text, err
	}
	return text, nil
}

// Read is Decode of an old project's file at path, with an empty file as one document without content.
func Read(path string) ([]*yaml.Node, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	docs, err := Decode(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(docs) == 0 {
		docs = []*yaml.Node{{Kind: yaml.DocumentNode}}
	}
	return docs, nil
}

// Decode reads the documents of an old project with their comments, each line break as LF, and takes a key that a map has twice.
func Decode(raw []byte) ([]*yaml.Node, error) {
	loader, err := yaml.NewLoader(bytes.NewReader(WithLF(raw)), options())
	if err != nil {
		return nil, quiet(err)
	}
	var docs []*yaml.Node
	for {
		var doc yaml.Node
		if err := loader.Load(&doc); errors.Is(err, io.EOF) {
			return docs, nil
		} else if err != nil {
			return nil, quiet(err)
		}
		docs = append(docs, &doc)
	}
}

// DecodeNode reads a node of an old project into v, with the errors of the layer.
func DecodeNode(node *yaml.Node, v any) error { return quiet(node.Decode(v)) }

// WithLF is text with each of YAML's line breaks, CRLF, CR and LF, as one LF, and UTF-16 as it is.
func WithLF(text []byte) []byte {
	if !utf8.Valid(text) {
		return text
	}
	text = bytes.ReplaceAll(text, []byte("\r\n"), []byte("\n"))
	return bytes.ReplaceAll(text, []byte("\r"), []byte("\n"))
}

// Deref returns the target of an alias node, or node itself otherwise.
func Deref(node *yaml.Node) *yaml.Node {
	if node != nil && node.Kind == yaml.AliasNode {
		return node.Alias
	}
	return node
}

// Get is the value of key in the mapping m, or nil when m is not a mapping or lacks the key.
func Get(m *yaml.Node, key string) *yaml.Node {
	_, v := entry(m, key)
	return v
}

// Scalar is the text of the value of key in the mapping m, or empty.
func Scalar(m *yaml.Node, key string) string {
	if v := Get(m, key); v != nil {
		return v.Value
	}
	return ""
}

// Key is the node of the key itself in the mapping m, or nil.
func Key(m *yaml.Node, key string) *yaml.Node {
	k, _ := entry(m, key)
	return k
}

func entry(m *yaml.Node, key string) (k, v *yaml.Node) {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil, nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i], m.Content[i+1]
		}
	}
	return nil, nil
}

// EnsureSeq is the sequence under key in m, added empty when m lacks the key.
func EnsureSeq(m *yaml.Node, key string) (*yaml.Node, error) {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("cannot add %s: not inside a mapping", key)
	}
	if v := Get(m, key); v != nil {
		if v.Kind != yaml.SequenceNode {
			return nil, fmt.Errorf("%s is not a list", key)
		}
		return v, nil
	}
	v := &yaml.Node{Kind: yaml.SequenceNode}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, v)
	return v, nil
}

// LineStart is the byte offset in doc of the start of the line, counted from 1. Every line before it has to end in a line feed.
func LineStart(doc []byte, line int) int {
	offset := 0
	for ; line > 1; line-- {
		offset += bytes.IndexByte(doc[offset:], '\n') + 1
	}
	return offset
}

// EndOfMapping is where in an old project's text the block mapping m ends, and the column of its keys; it refuses one in flow style, or whose last value is not on one line.
func EndOfMapping(doc []byte, m *yaml.Node) (offset, indent int, err error) {
	if m.Kind != yaml.MappingNode || m.Style&yaml.FlowStyle != 0 || len(m.Content) == 0 {
		return 0, 0, fmt.Errorf("line %d: expected a block mapping", m.Line)
	}
	last := lastValue(m)
	offset = 0
	for line := 1; line <= last.Line; line++ {
		i := bytes.IndexByte(doc[offset:], '\n')
		if i < 0 {
			if line != last.Line {
				return 0, 0, fmt.Errorf("line %d is not in the file", last.Line)
			}
			i = len(doc) - offset
		}
		if line == last.Line {
			if !wholeOn(lineFrom(doc[offset:offset+i], last.Column-1), last) {
				return 0, 0, fmt.Errorf("line %d: the mapping ends in a value that is not one line", last.Line)
			}
			return offset + i, m.Content[0].Column - 1, nil
		}
		offset += i + 1
	}
	return offset, m.Content[0].Column - 1, nil
}

// lastValue returns the last value of the block mapping m that is not itself a block list or mapping.
func lastValue(m *yaml.Node) *yaml.Node {
	n := m
	for (n.Kind == yaml.MappingNode || n.Kind == yaml.SequenceNode) && n.Style&yaml.FlowStyle == 0 && len(n.Content) > 0 {
		n = n.Content[len(n.Content)-1]
	}
	return n
}

// wholeOn reports whether text, the rest of n's first line from n on, holds all of n: it parses to a node of
// n's kind, with n's value for a scalar.
func wholeOn(text []byte, n *yaml.Node) bool {
	docs, err := Decode(text)
	if err != nil {
		return false
	}
	if len(docs) == 0 || len(docs[0].Content) == 0 {
		return n.Kind == yaml.ScalarNode && n.Value == ""
	}
	parsed := docs[0].Content[0]
	return parsed.Kind == n.Kind && (n.Kind != yaml.ScalarNode || parsed.Value == n.Value)
}

// lineFrom is the part of line from the column on, or nothing when the line is shorter.
func lineFrom(line []byte, column int) []byte {
	if column > len(line) {
		return nil
	}
	return line[column:]
}
