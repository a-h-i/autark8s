// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package yamledit

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"

	"go.yaml.in/yaml/v4"
)

// options are how every text is loaded and dumped.
var options = yaml.Options(yaml.WithV4Defaults(), yaml.WithCompactSeqIndent(false), yaml.WithLineWidth(-1))

// File is the documents of a YAML text, held to be read and changed.
type File struct {
	docs []*yaml.Node
	err  error
}

// Node is a value in a File, good until a change replaces or removes it. A nil Node is one that is not there.
type Node struct {
	file   *File
	raw    *yaml.Node // as it stands in parent, an alias included
	parent *yaml.Node // nil for a document's value
	shared bool       // parent is read from more than one place
}

// Parse reads every document of text. A text without one is one empty document.
func Parse(text []byte) (*File, error) {
	loader, err := yaml.NewLoader(bytes.NewReader(text), options)
	if err != nil {
		return nil, quiet(err)
	}
	f := &File{}
	for {
		var doc yaml.Node
		if err := loader.Load(&doc); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, quiet(err)
		}
		f.docs = append(f.docs, &doc)
	}
	if len(f.docs) == 0 {
		null := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null"}
		f.docs = []*yaml.Node{{Kind: yaml.DocumentNode, Content: []*yaml.Node{null}}}
	}
	// Loading into nodes takes duplicate keys, bad merges and self-containing anchors; loading the data does not.
	if _, err := f.data(); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *File) data() ([]any, error) {
	all := make([]any, len(f.docs))
	for i, doc := range f.docs {
		if err := doc.Load(&all[i], options); err != nil {
			return nil, quiet(err)
		}
	}
	return all, nil
}

// Docs is the value of each document.
func (f *File) Docs() []*Node {
	docs := make([]*Node, len(f.docs))
	for i, doc := range f.docs {
		docs[i] = &Node{file: f, raw: doc.Content[0]}
	}
	return docs
}

// Bytes is the text of the documents, or the first error a change met.
func (f *File) Bytes() ([]byte, error) {
	if f.err != nil {
		return nil, f.err
	}
	var out bytes.Buffer
	dumper, err := yaml.NewDumper(&out, options)
	if err != nil {
		return nil, quiet(err)
	}
	for _, doc := range f.docs {
		out := clone(doc, map[*yaml.Node]*yaml.Node{})
		uncomment(out)
		if err := dumper.Dump(out); err != nil {
			return nil, quiet(err)
		}
	}
	if err := dumper.Close(); err != nil {
		return nil, quiet(err)
	}
	if err := f.readsBack(out.Bytes()); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// readsBack says why text does not hold the data the File does.
func (f *File) readsBack(text []byte) error {
	back, err := Parse(text)
	if err != nil {
		return fmt.Errorf("the changed YAML does not read back: %w", err)
	}
	want, err := f.data()
	if err != nil {
		return err
	}
	got, err := back.data()
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(got, want) {
		return errors.New("the changed YAML reads back as other data")
	}
	return nil
}

// clone copies n for the dumper, which rewrites the nodes it is given.
func clone(n *yaml.Node, copies map[*yaml.Node]*yaml.Node) *yaml.Node {
	c := *n
	copies[n] = &c
	c.Content = make([]*yaml.Node, len(n.Content))
	for i, child := range n.Content {
		c.Content[i] = clone(child, copies)
	}
	if target, ok := copies[n.Alias]; ok {
		c.Alias = target
	}
	return &c
}

// uncomment drops a key's line comment before an empty map or list, which the dumper would put between the two.
func uncomment(n *yaml.Node) {
	for i, c := range n.Content {
		empty := (c.Kind == yaml.MappingNode || c.Kind == yaml.SequenceNode) && len(c.Content) == 0
		if n.Kind == yaml.MappingNode && i%2 == 1 && empty {
			n.Content[i-1].LineComment = ""
		}
		uncomment(c)
	}
}

// Get is the value at the path of keys, through aliases and merges, or nil.
func (n *Node) Get(keys ...string) *Node {
	for _, key := range keys {
		if n == nil {
			return nil
		}
		m := deref(n.raw)
		if m.Kind != yaml.MappingNode {
			return nil
		}
		if i := index(m, key); i >= 0 {
			n = &Node{n.file, m.Content[i+1], m, n.inside()}
		} else if v := merged(m, key); v != nil {
			n = &Node{n.file, v, m, true}
		} else {
			return nil
		}
	}
	return n
}

// Items is the items of a list, or nil.
func (n *Node) Items() []*Node {
	if n == nil || deref(n.raw).Kind != yaml.SequenceNode {
		return nil
	}
	list := deref(n.raw)
	items := make([]*Node, len(list.Content))
	for i, item := range list.Content {
		items[i] = &Node{n.file, item, list, n.inside()}
	}
	return items
}

// Decode reads the value into v, and leaves v alone for a nil Node.
func (n *Node) Decode(v any) error {
	if n == nil {
		return nil
	}
	return quiet(n.raw.Load(v, options))
}

// Set puts value at the path of keys, or in place of this value without one, adding the maps the path lacks.
func (n *Node) Set(value any, keys ...string) {
	if at := n.make(keys, true); at != nil {
		if at.fixed() {
			at.file.fail(errShared)
		} else if v := at.file.node(value); v != nil {
			*at.raw = *v
		}
	}
}

// Append adds value to the list at the path of keys, adding the list and the maps the path lacks.
func (n *Node) Append(value any, keys ...string) {
	at := n.make(keys, false)
	if at == nil {
		return
	}
	list := deref(at.raw)
	switch {
	case at.inside():
		at.file.fail(errShared)
		return
	case isNull(list):
		*list = yaml.Node{Kind: yaml.SequenceNode}
	case list.Kind != yaml.SequenceNode:
		at.file.fail(fmt.Errorf("line %d: cannot append to what is not a list", list.Line))
		return
	}
	if v := at.file.node(value); v != nil {
		list.Content = append(list.Content, v)
	}
}

// Remove takes the value, with its key, out of the map or list that holds it.
func (n *Node) Remove() {
	switch {
	case n == nil:
		return
	case n.parent == nil:
		n.file.fail(errors.New("cannot remove a document"))
		return
	case n.fixed():
		n.file.fail(errShared)
		return
	}
	p := n.parent
	for i, c := range p.Content {
		if c != n.raw || p.Kind == yaml.MappingNode && i%2 == 0 {
			continue
		}
		if p.Kind == yaml.SequenceNode {
			p.Content = append(p.Content[:i], p.Content[i+1:]...)
			return
		}
		key := p.Content[i-1].Value
		p.Content = append(p.Content[:i-1], p.Content[i+1:]...)
		if merged(p, key) != nil {
			n.file.fail(fmt.Errorf("%s is also given by a merge, so it cannot be removed", key))
		}
		return
	}
}

var errShared = errors.New("cannot change a value that an alias or a merge also reads")

func (f *File) fail(err error) {
	if f.err == nil {
		f.err = err
	}
}

// make is the value at the path of keys, adding what is missing; override lets the last key be added over a merged one.
func (n *Node) make(keys []string, override bool) *Node {
	if n == nil {
		return nil
	}
	at := n
	for depth, key := range keys {
		m := deref(at.raw)
		if i := index(m, key); i >= 0 {
			at = &Node{at.file, m.Content[i+1], m, at.inside()}
			continue
		}
		if v := merged(m, key); v != nil && !(override && depth == len(keys)-1) {
			at = &Node{at.file, v, m, true}
			continue
		}
		switch {
		case at.inside():
			at.file.fail(errShared)
			return nil
		case isNull(m):
			*m = yaml.Node{Kind: yaml.MappingNode}
		case m.Kind != yaml.MappingNode:
			at.file.fail(fmt.Errorf("line %d: cannot set %s in what is not a map", m.Line, key))
			return nil
		}
		k, v := &yaml.Node{}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null"}
		k.SetString(key)
		m.Content = append(m.Content, k, v)
		at = &Node{at.file, v, m, false}
	}
	return at
}

func (f *File) node(value any) *yaml.Node {
	if _, ok := value.(*Node); ok {
		f.fail(errors.New("a Node is not a value: decode it first"))
		return nil
	}
	var v yaml.Node
	if err := v.Dump(value, options); err != nil {
		f.fail(quiet(err))
		return nil
	}
	return &v
}

// inside says what this value holds is read from more than one place.
func (n *Node) inside() bool {
	return n.shared || n.raw.Kind == yaml.AliasNode || n.file.aliased(n.raw)
}

// fixed says replacing or removing this value would change what another place reads.
func (n *Node) fixed() bool { return n.shared || n.file.aliased(n.raw) }

// aliased says some alias reads target.
func (f *File) aliased(target *yaml.Node) bool {
	var in func(*yaml.Node) bool
	in = func(n *yaml.Node) bool {
		if n.Kind == yaml.AliasNode {
			return n.Alias == target
		}
		for _, c := range n.Content {
			if in(c) {
				return true
			}
		}
		return false
	}
	for _, doc := range f.docs {
		if in(doc) {
			return true
		}
	}
	return false
}

// index is where the key itself stands in the map m, or -1.
func index(m *yaml.Node, key string) int {
	if m.Kind != yaml.MappingNode {
		return -1
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if k := deref(m.Content[i]); k.Kind == yaml.ScalarNode && k.Value == key && !isMerge(k) {
			return i
		}
	}
	return -1
}

// merged is the value a << in the map m gives key, or nil.
func merged(m *yaml.Node, key string) *yaml.Node {
	if m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if !isMerge(m.Content[i]) {
			continue
		}
		sources := []*yaml.Node{m.Content[i+1]}
		if sources[0].Kind == yaml.SequenceNode {
			sources = sources[0].Content
		}
		for _, source := range sources {
			source = deref(source)
			if at := index(source, key); at >= 0 {
				return source.Content[at+1]
			}
			if v := merged(source, key); v != nil {
				return v
			}
		}
	}
	return nil
}

func isMerge(k *yaml.Node) bool { return k.ShortTag() == "!!merge" }

func deref(n *yaml.Node) *yaml.Node {
	if n.Kind == yaml.AliasNode {
		return n.Alias
	}
	return n
}

func isNull(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && n.ShortTag() == "!!null" }

// quiet is the library's error without its text, which can quote the file; errors.As still reaches it.
func quiet(err error) error {
	if err == nil {
		return nil
	}
	return quietError{err}
}

type quietError struct{ err error }

func (e quietError) Unwrap() error { return e.err }

func (e quietError) Error() string {
	var load *yaml.LoadError
	if errors.As(e.err, &load) && load.Mark.Line > 0 {
		return fmt.Sprintf("yaml: cannot read line %d", load.Mark.Line)
	}
	return "yaml: cannot read a value"
}
