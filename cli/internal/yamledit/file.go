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
	"slices"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v4"
)

// options are how every text is loaded and dumped; applying them writes to them, so each use takes its own.
func options() yaml.Option {
	return yaml.Options(yaml.WithV4Defaults(), yaml.WithCompactSeqIndent(false), yaml.WithLineWidth(-1), yaml.WithQuotePreference(yaml.QuoteDouble))
}

// File is the documents of a YAML text, held to be read and changed.
type File struct {
	docs []*yaml.Node
	err  error
}

// Node is a place in a File, live while its value is in it: after a change replaced it, take its path again.
type Node struct {
	file   *File
	raw    *yaml.Node // as it stands in parent, an alias included; nil for an absent value
	parent *yaml.Node // nil for a document's value
	shared bool       // parent is read from more than one place
}

// Parse reads every document of text, with each line break as LF. A text without one is one empty document.
func Parse(text []byte) (*File, error) {
	loader, err := yaml.NewLoader(bytes.NewReader(WithLF(text)), options())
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
		if err := doc.Load(&all[i], options()); err != nil {
			return nil, quiet(err)
		}
	}
	return all, nil
}

// Marshal is value as the text of one document.
func Marshal(value any) ([]byte, error) {
	text, err := yaml.Dump(value, options())
	return text, quiet(err)
}

// Quoted is a string that is always written in quotes.
type Quoted string

// MarshalYAML gives the string as a node in double quotes.
func (q Quoted) MarshalYAML() (any, error) {
	return &yaml.Node{Kind: yaml.ScalarNode, Style: yaml.DoubleQuotedStyle, Value: string(q)}, nil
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
	text, err := dump(f.docs)
	if err != nil {
		return nil, err
	}
	if err := f.readsBack(text); err != nil {
		return nil, err
	}
	return text, nil
}

// dump is the text of the documents, whose nodes it leaves as they are.
func dump(docs []*yaml.Node) ([]byte, error) {
	var out bytes.Buffer
	dumper, err := yaml.NewDumper(&out, options())
	if err != nil {
		return nil, quiet(err)
	}
	for _, doc := range docs {
		copied := clone(doc, map[*yaml.Node]*yaml.Node{})
		uncomment(copied)
		if err := dumper.Dump(copied); err != nil {
			return nil, quiet(err)
		}
	}
	if err := dumper.Close(); err != nil {
		return nil, quiet(err)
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

// Get is the value at the path of keys, through aliases and merges; a map it can't read is the File's error.
func (n *Node) Get(keys ...string) *Node {
	if !n.file.text(keys) {
		return &Node{file: n.file}
	}
	for _, key := range keys {
		absent := &Node{file: n.file}
		if !n.Exists() || deref(n.raw).Kind != yaml.MappingNode {
			return absent
		}
		m := deref(n.raw)
		if !plain(m) {
			n.file.fail(errNotPlain(m))
			return absent
		}
		if i := index(m, key); i >= 0 {
			n = &Node{n.file, m.Content[i+1], m, n.inside()}
		} else if v := merged(m, key); v != nil {
			n = &Node{n.file, v, m, true}
		} else {
			return absent
		}
	}
	return n
}

// Exists says there is a value here.
func (n *Node) Exists() bool { return n.raw != nil }

// Shared says the value is read from more than one place, such as a key a merge gives.
func (n *Node) Shared() bool { return n.shared }

// Items is the items of a list, or none.
func (n *Node) Items() []*Node {
	if !n.Exists() || deref(n.raw).Kind != yaml.SequenceNode {
		return nil
	}
	list := deref(n.raw)
	items := make([]*Node, len(list.Content))
	for i, item := range list.Content {
		items[i] = &Node{n.file, item, list, n.inside()}
	}
	return items
}

// Keys are the keys of a map in the order it has them, without those a merge gives, or none.
func (n *Node) Keys() []string {
	if !n.Exists() || deref(n.raw).Kind != yaml.MappingNode {
		return nil
	}
	var keys []string
	m := deref(n.raw)
	for i := 0; i+1 < len(m.Content); i += 2 {
		if !isMerge(m.Content[i]) {
			keys = append(keys, deref(m.Content[i]).Value)
		}
	}
	return keys
}

// Decode reads the value into v, and leaves v alone when there is none.
func (n *Node) Decode(v any) error {
	if !n.Exists() {
		return nil
	}
	return quiet(n.raw.Load(v, options()))
}

// Text is the value as text, and false when it is not a string.
func (n *Node) Text() (string, bool) {
	if !n.Exists() {
		return "", false
	}
	v := deref(n.raw)
	return v.Value, v.Kind == yaml.ScalarNode && v.ShortTag() == "!!str"
}

// Indirect is the line of the first null, alias or merge at or inside this value, or 0.
func (n *Node) Indirect() int {
	if !n.Exists() {
		return 0
	}
	return indirect(n.raw)
}

func indirect(n *yaml.Node) int {
	if n.Kind == yaml.AliasNode || n.Tag == "!!merge" || n.Kind == yaml.ScalarNode && isNull(n) {
		return n.Line
	}
	for _, child := range n.Content {
		if line := indirect(child); line > 0 {
			return line
		}
	}
	return 0
}

// plainTags are the tags of the scalars that are read as they are written.
var plainTags = []string{"!!str", "!!int", "!!float", "!!bool", "!!null"}

// OtherTag is the line of the first scalar written with a tag that is none of a plain scalar's, such as !!binary, or 0.
func (f *File) OtherTag() int {
	for _, doc := range f.docs {
		if line := otherTag(doc); line > 0 {
			return line
		}
	}
	return 0
}

func otherTag(n *yaml.Node) int {
	if n.Kind == yaml.ScalarNode && n.Style&yaml.TaggedStyle != 0 && !slices.Contains(plainTags, n.ShortTag()) {
		return n.Line
	}
	for _, child := range n.Content {
		if line := otherTag(child); line > 0 {
			return line
		}
	}
	return 0
}

// Set puts value at the path of keys, or here without one, adding the maps it lacks; float64(1) is written as 1.
func (n *Node) Set(value any, keys ...string) {
	if at := n.make(keys, true); at != nil {
		if at.fixed() {
			at.file.fail(errShared)
		} else if v := at.file.node(value); v != nil {
			at.replace(v)
		}
	}
}

// SetText is Set for a text, and keeps the comments of a value it replaces.
func (n *Node) SetText(text string, keys ...string) {
	old := n.Get(keys...).raw
	n.Set(text, keys...)
	if at := n.Get(keys...).raw; old != nil && at != nil {
		at.HeadComment, at.LineComment, at.FootComment = old.HeadComment, old.LineComment, old.FootComment
	}
}

// SetTexts is Set for a list of texts, and keeps its items' comments: a text that stays keeps its own, and those of one that
// goes stand above the list's key.
func (n *Node) SetTexts(texts []string, keys ...string) {
	old := n.Get(keys...).Items()
	n.Set(texts, keys...)
	list := n.Get(keys...)
	if n.file.err != nil {
		return
	}
	key := list.parent.Content[index(list.parent, keys[len(keys)-1])]
	above, added := []string{key.HeadComment}, slices.Clone(list.raw.Content)
	for _, item := range old {
		if i := slices.IndexFunc(added, func(to *yaml.Node) bool { return to.Value == deref(item.raw).Value }); i >= 0 {
			added[i].HeadComment, added[i].LineComment, added[i].FootComment = item.raw.HeadComment, item.raw.LineComment, item.raw.FootComment
			added = slices.Delete(added, i, i+1)
			continue
		}
		above = append(above, item.raw.HeadComment, item.raw.LineComment, item.raw.FootComment)
	}
	key.HeadComment = strings.Join(slices.DeleteFunc(above, func(c string) bool { return c == "" }), "\n")
}

// replace puts v where this value stands, and leaves the handle on v.
func (n *Node) replace(v *yaml.Node) {
	holders := []*yaml.Node{n.parent}
	if n.parent == nil {
		holders = n.file.docs
	}
	for _, p := range holders {
		for i, c := range p.Content {
			if c == n.raw {
				p.Content[i], n.raw = v, v
				return
			}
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
	case !n.Exists() || !n.live():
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
			n.file.fail(fmt.Errorf("line %d: cannot remove a key that a merge also gives", p.Line))
		}
		return
	}
}

func errNotPlain(m *yaml.Node) error {
	return fmt.Errorf("line %d: cannot use a map unless its keys are plain strings, each once", m.Line)
}

var errShared = errors.New("cannot change a value that an alias or a merge also reads")

func (f *File) fail(err error) {
	if f.err == nil {
		f.err = err
	}
}

// make is the value at the path of keys, adding what is missing; override lets the last key be added over a merged one.
func (n *Node) make(keys []string, override bool) *Node {
	if !n.file.text(keys) || !n.live() {
		return nil
	}
	at := n
	for depth, key := range keys {
		m := deref(at.raw)
		if m.Kind == yaml.MappingNode && !plain(m) {
			at.file.fail(errNotPlain(m))
			return nil
		}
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
			at.file.fail(fmt.Errorf("line %d: cannot set a key in what is not a map", m.Line))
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
	if err := v.Dump(value, options()); err != nil {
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
	return f.some(func(n *yaml.Node) bool { return n.Kind == yaml.AliasNode && n.Alias == target })
}

// live says this value is still in the File, and records the error of a change when it is not.
func (n *Node) live() bool {
	if n.file.some(func(c *yaml.Node) bool { return c == n.raw }) {
		return true
	}
	n.file.fail(errors.New("cannot change a value that is not in the file"))
	return false
}

// some says match accepts a node of some document.
func (f *File) some(match func(*yaml.Node) bool) bool {
	var in func(*yaml.Node) bool
	in = func(n *yaml.Node) bool { return match(n) || slices.ContainsFunc(n.Content, in) }
	return slices.ContainsFunc(f.docs, in)
}

// text says every key can be written as a string, and records the error of one that cannot.
func (f *File) text(keys []string) bool {
	if slices.ContainsFunc(keys, func(k string) bool { return !utf8.ValidString(k) }) {
		f.fail(errors.New("a key is not UTF-8"))
		return false
	}
	return true
}

// plain says the keys of m, and of each map it merges, are strings written as such, none twice, with one << at most.
func plain(m *yaml.Node) bool {
	seen, merges := map[string]bool{}, 0
	for i := 0; i+1 < len(m.Content); i += 2 {
		k := m.Content[i]
		switch {
		case k.Kind == yaml.ScalarNode && isMerge(k):
			if merges++; merges > 1 || k.Value != "<<" {
				return false
			}
			for _, source := range sources(m.Content[i+1]) {
				if !plain(source) {
					return false
				}
			}
		case k.Kind != yaml.ScalarNode || k.ShortTag() != "!!str" || k.Anchor != "" || seen[k.Value]:
			return false
		default:
			seen[k.Value] = true
		}
	}
	return true
}

// sources are the maps that the value of a << names.
func sources(v *yaml.Node) []*yaml.Node {
	named := []*yaml.Node{v}
	if v.Kind == yaml.SequenceNode {
		named = v.Content
	}
	maps := make([]*yaml.Node, len(named))
	for i, n := range named {
		maps[i] = deref(n)
	}
	return maps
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
		for _, source := range sources(m.Content[i+1]) {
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

// reasons are the library's messages that an error of the layer repeats; none of them can quote the file.
var reasons = []string{
	"block sequence entries are not allowed in this context",
	"did not find expected ',' or ']'",
	"did not find expected ',' or '}'",
	"did not find expected '-' indicator",
	"did not find expected <document start>",
	"did not find expected key",
	"did not find expected node content",
	"found a tab character that violates indentation",
	"found character that cannot start any token",
	"found unexpected end of stream",
	"found unknown escape character",
	"mapping values are not allowed in this context",
}

// keyTwice is the reason for a key that a map has twice, whose name the library quotes.
const keyTwice = "a key is already defined in this map"

// reason is what is wrong in fixed words, or empty for a message that is not one of the known ones.
func reason(message string) string {
	if slices.Contains(reasons, message) {
		return message
	}
	if strings.HasPrefix(message, "mapping key ") && strings.Contains(message, " already defined at line ") {
		return keyTwice
	}
	return ""
}

// quiet is the library's error without text of the file, which it can quote; errors.As still reaches it.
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
		text := fmt.Sprintf("yaml: cannot read line %d", load.Mark.Line)
		if why := reason(load.Message); why != "" {
			text += ": " + why
		}
		return text
	}
	return "yaml: cannot read a value"
}
