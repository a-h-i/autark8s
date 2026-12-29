// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package yamledit

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// source is a text with what the parser says of it, so a node can be found in the bytes. Lines are counted from 1.
type source struct {
	body     []byte
	root     *yaml.Node
	second   int // the line of a second document, or 0
	lines    []int
	comments map[int]int // the offset of each comment's #, by its line
	opaque   map[int]int // the end of each quoted or block scalar, by its offset
}

func read(body []byte) (*source, error) {
	docs, err := Decode(body)
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 || len(docs[0].Content) == 0 {
		return nil, fmt.Errorf("the file is empty")
	}
	d := &source{body: body, root: docs[0].Content[0], lines: []int{0}, comments: map[int]int{}, opaque: map[int]int{}}
	if len(docs) > 1 {
		d.second = docs[1].Line
		if len(docs[1].Content) > 0 {
			d.second = docs[1].Content[0].Line
		}
		return d, nil
	}
	for i, b := range body {
		if b == '\n' && i+1 < len(body) {
			d.lines = append(d.lines, i+1)
		}
	}
	walk(d.root, d.markOpaque)
	for i := 0; i < len(body); i++ {
		if end, ok := d.opaque[i]; ok {
			i = end - 1
		} else if body[i] == '#' && (i == 0 || strings.IndexByte(" \t\n]},\"'", body[i-1]) >= 0) {
			d.comments[d.line(i)] = i
			i = d.lineEnd(d.line(i)) - 1
		}
	}
	return d, nil
}

func walk(n *yaml.Node, visit func(*yaml.Node)) {
	visit(n)
	for _, c := range n.Content {
		walk(c, visit)
	}
}

// find is the map at the path, whether it is written inside braces, and the key it is under.
func (d *source) find(path []string) (m *yaml.Node, braced bool, parent *yaml.Node, err error) {
	m = d.root
	for _, key := range path {
		braced = braced || m.Style&yaml.FlowStyle != 0
		parent = Key(m, key)
		if m = Get(m, key); m == nil || m.Kind != yaml.MappingNode {
			return nil, false, nil, fmt.Errorf("there is no map at %s", strings.Join(path, "."))
		}
	}
	if len(m.Content) > 0 {
		braced = braced || m.Style&yaml.FlowStyle != 0
	}
	return m, braced, parent, nil
}

// twice is the first key that a mapping holds again, outside the values that are removed.
func twice(n, from *yaml.Node, removed map[*yaml.Node]bool) (*yaml.Node, string) {
	seen := map[string]bool{}
	for i := 0; i < len(n.Content); i++ {
		c := n.Content[i]
		if n.Kind == yaml.MappingNode && i%2 == 0 && c.Kind == yaml.ScalarNode {
			id := c.ShortTag() + " " + c.Value
			if seen[id] {
				return c, c.Value
			}
			seen[id] = true
			if n == from && removed[c] {
				i++
				continue
			}
		}
		if key, name := twice(c, from, removed); key != nil {
			return key, name
		}
	}
	return nil, ""
}

// offset is where the node starts, its anchor or tag included: the parser counts a column in characters.
func (d *source) offset(n *yaml.Node) int {
	i := d.lineStart(n.Line)
	for column := 1; column < n.Column && i < len(d.body); column++ {
		_, size := utf8.DecodeRune(d.body[i:])
		i += size
	}
	return i
}

// line is the line that holds the offset.
func (d *source) line(offset int) int {
	i, found := slices.BinarySearch(d.lines, offset)
	if found {
		return i + 1
	}
	return i
}

func (d *source) lineStart(line int) int {
	if line > len(d.lines) {
		return len(d.body)
	}
	return d.lines[line-1]
}

// lineEnd is the offset of the line's line end, or of the end of the text.
func (d *source) lineEnd(line int) int {
	end := d.lineStart(line + 1)
	return d.lineStart(line) + len(bytes.TrimRight(d.body[d.lineStart(line):end], "\r\n"))
}

func (d *source) eol() string {
	if bytes.Contains(d.body, []byte("\r\n")) {
		return "\r\n"
	}
	return "\n"
}

// lead is the white space the line starts with.
func (d *source) lead(line int) string {
	text := d.body[d.lineStart(line):d.lineEnd(line)]
	return string(text[:len(text)-len(bytes.TrimLeft(text, " \t"))])
}

func (d *source) blank(line int) bool {
	return len(d.lead(line)) == d.lineEnd(line)-d.lineStart(line)
}

// inComment reports whether the offset is in a comment.
func (d *source) inComment(offset int) bool {
	at, ok := d.comments[d.line(offset)]
	return ok && at <= offset && offset < d.lineEnd(d.line(offset))
}

func (d *source) commentOnly(line int) bool {
	at, ok := d.comments[line]
	return ok && at == d.lineStart(line)+len(d.lead(line))
}

// firstOnLine reports whether only white space is before the offset on its line.
func (d *source) firstOnLine(offset int) bool {
	return len(bytes.TrimSpace(d.body[d.lineStart(d.line(offset)):offset])) == 0
}

// leads reports whether only white space, or a comma before it, is before the offset on its line.
func (d *source) leads(offset int) bool {
	before := bytes.TrimSpace(d.body[d.lineStart(d.line(offset)):offset])
	return len(before) == 0 || string(before) == ","
}

// above is the first line of the comments directly above an entry that leads its line, or the entry's line.
func (d *source) above(offset int) int {
	top := d.line(offset)
	for d.leads(offset) && top > 1 && d.commentOnly(top-1) {
		top--
	}
	return top
}

// previous is the offset of the last byte before the given one that is neither white space nor in a comment, or -1.
func (d *source) previous(offset int) int {
	for i := offset - 1; i >= 0; i-- {
		if !d.inComment(i) && strings.IndexByte(" \t\r\n", d.body[i]) < 0 {
			return i
		}
	}
	return -1
}

// next is the offset of the first byte from the given one that is neither white space nor in a comment.
func (d *source) next(offset int) int {
	i := offset
	for i < len(d.body) && (d.inComment(i) || strings.IndexByte(" \t\r\n", d.body[i]) >= 0) {
		i++
	}
	return i
}

// explicit reports whether a `?` stands before the key.
func (d *source) explicit(key *yaml.Node) bool {
	i := d.previous(d.offset(key))
	return i >= 0 && d.body[i] == '?' && (i == 0 || strings.IndexByte(" \t\n{[,", d.body[i-1]) >= 0)
}

// markOpaque records where a quoted or block scalar is, so nothing in it is read as a comment or a bracket.
func (d *source) markOpaque(n *yaml.Node) {
	if n.Kind != yaml.ScalarNode || n.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle|yaml.LiteralStyle|yaml.FoldedStyle) == 0 {
		return
	}
	i := d.offset(n)
	for i < len(d.body) && (d.body[i] == '&' || d.body[i] == '!') {
		for i < len(d.body) && strings.IndexByte(" \t\r\n", d.body[i]) < 0 {
			i++
		}
		for i < len(d.body) && strings.IndexByte(" \t\r\n#", d.body[i]) >= 0 {
			if d.body[i] == '#' {
				i = d.lineEnd(d.line(i))
			} else {
				i++
			}
		}
	}
	if n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
		d.markBlock(n, d.line(i))
		return
	}
	quote := d.body[i]
	for j := i + 1; j < len(d.body); j++ {
		switch {
		case quote == '"' && d.body[j] == '\\':
			j++
		case quote == '\'' && d.body[j] == '\'' && j+1 < len(d.body) && d.body[j+1] == '\'':
			j++
		case d.body[j] == quote:
			d.opaque[i] = j + 1
			return
		}
	}
}

// markBlock records the lines of the block scalar whose header is on the given line.
func (d *source) markBlock(n *yaml.Node, header int) {
	if strings.TrimSpace(n.Value) == "" {
		return
	}
	indent, end := 0, 0
	for line := header + 1; line <= len(d.lines); line++ {
		if d.blank(line) {
			continue
		}
		if indent == 0 {
			indent = len(d.lead(line))
		}
		if len(d.lead(line)) < indent {
			break
		}
		end = d.lineEnd(line)
	}
	if end > 0 {
		d.opaque[d.lineStart(header+1)] = end
	}
}
