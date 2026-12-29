// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package yamledit

import (
	"bytes"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// means reports whether edited reads as old with the change made to its values, and holds no other document.
func means(old, edited []byte, change Change) bool {
	before, err := Decode(old)
	if err != nil || len(before) != 1 {
		return false
	}
	after, err := Decode(edited)
	if err != nil || len(after) != 1 {
		return false
	}
	m := before[0].Content[0]
	for _, key := range change.path {
		if m = Get(m, key); m == nil {
			return false
		}
	}
	var want []*yaml.Node
	for i := 0; i+1 < len(m.Content); i += 2 {
		if !slices.Contains(change.keys, m.Content[i].Value) {
			want = append(want, m.Content[i], m.Content[i+1])
		}
	}
	for _, e := range change.puts {
		key, value := new(yaml.Node), new(yaml.Node)
		if key.Encode(e.Key) != nil || value.Encode(e.Value) != nil {
			return false
		}
		want = append(want, key, value)
	}
	m.Content = want
	return sameData(before[0], after[0])
}

// sameData compares kinds, types, values and order, and no layout.
func sameData(a, b *yaml.Node) bool {
	if a.Kind != b.Kind || len(a.Content) != len(b.Content) {
		return false
	}
	if a.Kind != yaml.DocumentNode && a.ShortTag() != b.ShortTag() {
		return false
	}
	if a.Kind == yaml.ScalarNode && a.Value != b.Value {
		return false
	}
	return slices.EqualFunc(a.Content, b.Content, sameData)
}

// untouched reports whether edited is old outside the ranges of the edits, with each edit's text in place of its range.
func untouched(old, edited []byte, edits []splice) bool {
	o, n := 0, 0
	same := func(want []byte) bool {
		if len(want) > len(edited)-n || !bytes.Equal(edited[n:n+len(want)], want) {
			return false
		}
		n += len(want)
		return true
	}
	for _, e := range edits {
		if !same(old[o:e.start]) || !same([]byte(e.text)) {
			return false
		}
		o = e.end
	}
	return same(old[o:]) && n == len(edited)
}

// cutsOnlyWhatGoes reports whether the edits cut only the removed entries, the comments they own, commas and
// white space, and no blank line outside an entry. It tells an entry's lines apart from the search for what to cut.
func (d *source) cutsOnlyWhatGoes(m *yaml.Node, removed map[*yaml.Node]bool, edits []splice) bool {
	gone := map[*yaml.Node]bool{}
	owned := map[int]bool{}
	for i := 0; i+1 < len(m.Content); i += 2 {
		key, value := m.Content[i], m.Content[i+1]
		if !removed[key] {
			continue
		}
		last := key.Line
		for _, part := range []*yaml.Node{key, value} {
			walk(part, func(n *yaml.Node) {
				gone[n] = true
				last = max(last, n.Line)
			})
		}
		if m.Style&yaml.FlowStyle != 0 || value.Style&yaml.FlowStyle != 0 {
			last = d.closingLine(d.offset(value), last)
		}
		if m.Style&yaml.FlowStyle == 0 {
			last = d.indentedUntil(last, key.Column-1)
		}
		last = d.scalarsUntil(key.Line, last)
		for line := key.Line; line <= last; line++ {
			owned[line] = true
		}
		for line := key.Line - 1; line >= 1 && d.leads(d.offset(key)) && d.startsWith(line, "#"); line-- {
			owned[line] = true
		}
	}
	kept := map[int]bool{}
	shared := map[int]bool{}
	walk(d.root, func(n *yaml.Node) {
		if n.Kind != yaml.MappingNode || gone[n] {
			return
		}
		for i := 0; i < len(n.Content); i += 2 {
			if !gone[n.Content[i]] {
				kept[d.offset(n.Content[i])] = true
				// Only an entry of the same map can share a removed entry's comment.
				shared[n.Content[i].Line] = shared[n.Content[i].Line] || n == m
			}
		}
	})
	// An empty map's braces give way to a block; no byte of another map's closing brace and after may go.
	open, closing := -1, len(d.body)
	if m.Style&yaml.FlowStyle != 0 {
		open, closing, _ = d.braces(m)
	}
	emptied := -1
	if len(m.Content) == 0 {
		emptied, closing = closing, len(d.body)
	}
	for _, e := range edits {
		if e.end > e.start && e.end > closing {
			return false
		}
		for at := e.start; at < e.end; at++ {
			line := d.line(at)
			separator := strings.IndexByte(" \t\r\n,", d.body[at]) >= 0
			brace := emptied >= 0 && (at == open || at == emptied)
			comment := d.body[at] == '#' && d.inComment(at)
			if kept[at] || !owned[line] && !brace && (d.blank(line) || !separator) || comment && shared[line] {
				return false
			}
		}
	}
	return true
}

func (d *source) startsWith(line int, prefixes ...string) bool {
	rest := d.body[d.lineStart(line)+len(d.lead(line)) : d.lineEnd(line)]
	return slices.ContainsFunc(prefixes, func(p string) bool { return bytes.HasPrefix(rest, []byte(p)) })
}

// indentedUntil is the last line of an entry of a block map: those after it that are indented deeper than its key.
func (d *source) indentedUntil(last, column int) int {
	for line := last + 1; line <= len(d.lines); line++ {
		if d.blank(line) || d.startsWith(line, "#") {
			continue
		}
		indent := len(d.lead(line))
		if indent < column || indent == column && !d.startsWith(line, "}", "]") {
			break
		}
		last = line
	}
	return last
}

// scalarsUntil is the last line of an entry with the quoted and block scalars that start in it.
func (d *source) scalarsUntil(first, last int) int {
	for start, end := range d.opaque {
		if line := d.line(start); first <= line && line <= last {
			last = max(last, d.line(end-1))
		}
	}
	return last
}

// closingLine is the line where the brackets that the value opens are closed, from at least the given line.
func (d *source) closingLine(value, last int) int {
	depth := 0
	for at := value; at < len(d.body) && (d.line(at) <= last || depth > 0); at++ {
		if end, quoted := d.opaque[at]; quoted {
			at = end - 1
		} else if !d.inComment(at) {
			switch d.body[at] {
			case '{', '[':
				depth++
			case '}', ']':
				if depth--; depth < 0 {
					return max(last, d.line(at))
				}
			}
		}
		last = max(last, d.line(at))
	}
	return last
}
