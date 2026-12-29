// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package yamledit

import (
	"bytes"
	"slices"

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

// touchedOnly reports whether edited is old with the edits made, and no edit takes a byte that is to be kept.
func touchedOnly(old, edited []byte, edits []splice, keep []int) bool {
	for _, e := range edits {
		if slices.ContainsFunc(keep, func(at int) bool { return e.start <= at && at < e.end }) {
			return false
		}
	}
	return bytes.Equal(spliced(old, edits), edited)
}

// toKeep is where each key that stays starts, and each comment that no removed entry owns.
// It finds an entry's lines by their indent, apart from the search for what to cut.
func (d *source) toKeep(m *yaml.Node, removed map[*yaml.Node]bool) []int {
	gone := map[*yaml.Node]bool{}
	owned := map[int]bool{}
	for i := 0; i+1 < len(m.Content); i += 2 {
		key := m.Content[i]
		if !removed[key] {
			continue
		}
		walk(key, func(n *yaml.Node) { gone[n] = true })
		walk(m.Content[i+1], func(n *yaml.Node) { gone[n] = true })
		first := d.line(d.offset(key))
		last := first
		for line := first + 1; line <= len(d.lines); line++ {
			if d.blank(line) || d.commentOnly(line) {
				continue
			}
			indent := len(d.lead(line))
			start := d.body[d.lineStart(line)+indent]
			if indent < key.Column-1 || indent == key.Column-1 && start != '}' && start != ']' {
				break
			}
			last = line
		}
		for line := d.above(d.offset(key)); line <= last; line++ {
			if !d.keptOn(m, removed, line) {
				owned[line] = true
			}
		}
	}
	if m.Style&yaml.FlowStyle != 0 {
		_, closing := d.braces(m)
		for line, at := range d.comments {
			if at > closing {
				delete(owned, line)
			}
		}
	}
	var keep []int
	for line, at := range d.comments {
		if !owned[line] {
			keep = append(keep, at)
		}
	}
	walk(d.root, func(n *yaml.Node) {
		if n.Kind != yaml.MappingNode || gone[n] {
			return
		}
		for i := 0; i < len(n.Content); i += 2 {
			if !gone[n.Content[i]] {
				keep = append(keep, d.offset(n.Content[i]))
			}
		}
	})
	return keep
}
