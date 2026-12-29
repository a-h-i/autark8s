// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package yamledit

import (
	"bytes"
	"cmp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// splice replaces the bytes from start to end with text.
type splice struct {
	start, end int
	text       string
}

// spliced makes the edits, which are in order and don't overlap.
func spliced(body []byte, edits []splice) []byte {
	var out []byte
	done := 0
	for _, e := range edits {
		out = append(append(out, body[done:e.start]...), e.text...)
		done = e.end
	}
	return append(out, body[done:]...)
}

// entryEnd is the last line that the entry of a block map holds: before what follows it, without the blank and comment lines.
func (d *source) entryEnd(key, value *yaml.Node) int {
	mine := map[*yaml.Node]bool{}
	walk(value, func(n *yaml.Node) { mine[n] = true })
	from, next := d.offset(key), len(d.body)
	walk(d.root, func(n *yaml.Node) {
		if at := d.offset(n); at > from && !mine[n] {
			next = min(next, at)
		}
	})
	first, bound := d.line(from), len(d.lines)+1
	if next < len(d.body) {
		bound = d.line(next)
	}
	for line := first + 1; line < bound; line++ {
		text := d.body[d.lineStart(line):d.lineEnd(line)]
		if bytes.HasPrefix(text, []byte("---")) || bytes.HasPrefix(text, []byte("...")) {
			bound = line
		}
	}
	end := bound - 1
	column := d.offset(key) - d.lineStart(first)
	for end > first && (d.blank(end) || d.commentOnly(end) || len(d.lead(end)) <= column && d.questionMark(end)) {
		end--
	}
	return end
}

// questionMark reports whether the line holds only the `?` of a key that follows.
func (d *source) questionMark(line int) bool {
	at := d.lineStart(line) + len(d.lead(line))
	return at < d.lineEnd(line) && d.body[at] == '?' && d.previous(d.lineEnd(line)) == at
}

// removeLines cuts the lines of the removed entries of a block map, and writes `{}` where none is left.
func (d *source) removeLines(m *yaml.Node, removed map[*yaml.Node]bool) []splice {
	var cuts []splice
	for i := 0; i+1 < len(m.Content); i += 2 {
		if key := m.Content[i]; removed[key] {
			top := d.above(d.offset(key))
			end := d.lineStart(d.entryEnd(key, m.Content[i+1]) + 1)
			cuts = append(cuts, splice{start: d.lineStart(top), end: end})
		}
	}
	cuts = d.joined(cuts)
	if len(removed) == len(m.Content)/2 {
		at := d.previous(d.offset(m.Content[0])) + 1
		cuts = append([]splice{{start: at, end: at, text: " {}"}}, cuts...)
	}
	return cuts
}

// joined puts the cuts in order, merges those that meet, and leaves a text without a last line end that way.
func (d *source) joined(cuts []splice) []splice {
	slices.SortFunc(cuts, func(a, b splice) int { return cmp.Compare(a.start, b.start) })
	var out []splice
	for _, c := range cuts {
		if n := len(out); n > 0 && c.start <= out[n-1].end {
			out[n-1].end = max(out[n-1].end, c.end)
			continue
		}
		out = append(out, c)
	}
	if n := len(out); n > 0 && out[n-1].end == len(d.body) && !bytes.HasSuffix(d.body, []byte("\n")) && out[n-1].start > 0 {
		if line := d.line(out[n-1].start) - 1; !d.blank(line) {
			out[n-1].start = d.lineEnd(line)
		}
	}
	return out
}

// valueEnd is the offset after the value that starts at from, inside braces or a brace itself.
func (d *source) valueEnd(from int) int {
	depth := 0
	from = d.content(from)
	i := from
	for i < len(d.body) {
		if end, ok := d.opaque[i]; ok {
			i = end
			continue
		}
		if d.inComment(i) {
			if depth == 0 {
				break
			}
			i = d.lineEnd(d.line(i))
			continue
		}
		switch d.body[i] {
		case '{', '[':
			depth++
		case '}', ']':
			if depth == 0 {
				return from + len(bytes.TrimRight(d.body[from:i], " \t\r\n"))
			}
			if depth--; depth == 0 {
				return i + 1
			}
		case ',':
			if depth == 0 {
				return from + len(bytes.TrimRight(d.body[from:i], " \t\r\n"))
			}
		}
		i++
	}
	return from + len(bytes.TrimRight(d.body[from:i], " \t\r\n"))
}

// content is where the value that starts at the offset goes on after its anchor and tag.
func (d *source) content(offset int) int {
	i := d.next(offset)
	for i < len(d.body) && (d.body[i] == '&' || d.body[i] == '!') {
		for i < len(d.body) && strings.IndexByte(" \t\r\n", d.body[i]) < 0 {
			i++
		}
		i = d.next(i)
	}
	return i
}

// braces is where the map's own braces are, when both can be told.
func (d *source) braces(m *yaml.Node) (open, closing int, ok bool) {
	open = d.content(d.offset(m))
	if open >= len(d.body) || d.body[open] != '{' {
		return 0, 0, false
	}
	closing = d.valueEnd(open) - 1
	return open, closing, closing > open && closing < len(d.body) && d.body[closing] == '}'
}

// run is removed entries of a map in braces that share their lines, from the first key to the end of the last value.
type run struct{ start, end int }

func (d *source) runs(m *yaml.Node, removed map[*yaml.Node]bool) []run {
	var out []run
	previous := false
	for i := 0; i+1 < len(m.Content); i += 2 {
		key := m.Content[i]
		if !removed[key] {
			previous = false
			continue
		}
		start, end := d.offset(key), d.valueEnd(d.offset(m.Content[i+1]))
		if n := len(out); previous && d.line(out[n-1].end-1) == d.line(start) {
			out[n-1].end = end
		} else {
			out = append(out, run{start, end})
		}
		previous = true
	}
	return out
}

func (d *source) removeInBraces(m *yaml.Node, removed map[*yaml.Node]bool) []splice {
	var cuts []splice
	for _, r := range d.runs(m, removed) {
		cuts = append(cuts, d.removeRun(m, removed, r)...)
	}
	cuts = d.joined(cuts)
	open, closing, _ := d.braces(m)
	if len(removed) == len(m.Content)/2 && d.emptied(cuts, open, closing) {
		return []splice{{start: open + 1, end: closing}}
	}
	return cuts
}

// emptied reports whether the cuts leave nothing between the braces but white space without a blank line.
func (d *source) emptied(cuts []splice, open, closing int) bool {
	within := make([]splice, len(cuts))
	for i, c := range cuts {
		within[i] = splice{start: c.start - open - 1, end: c.end - open - 1}
	}
	rest := spliced(d.body[open+1:closing], within)
	return len(bytes.TrimSpace(rest)) == 0 && bytes.Count(rest, []byte("\n")) <= 1
}

// keptOn reports whether an entry that stays starts on the line.
func (d *source) keptOn(m *yaml.Node, removed map[*yaml.Node]bool, line int) bool {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if !removed[m.Content[i]] && m.Content[i].Line == line {
			return true
		}
	}
	return false
}

// spaces is the offset after the spaces and tabs from the given one.
func (d *source) spaces(offset int) int {
	for offset < len(d.body) && (d.body[offset] == ' ' || d.body[offset] == '\t') {
		offset++
	}
	return offset
}

// removeRun cuts the run's lines where it has them to itself, and else its bytes and the comments above it.
// The one comma that goes with it is cut apart from it, so nothing that stands between them is taken.
func (d *source) removeRun(m *yaml.Node, removed map[*yaml.Node]bool, r run) []splice {
	line := d.line(r.end - 1)
	comma := d.next(r.end)
	hasComma := comma < len(d.body) && d.body[comma] == ','
	commaHere := hasComma && d.line(comma) == line
	after := r.end
	if commaHere {
		after = comma + 1
	}
	rest := bytes.TrimSpace(d.body[after:d.lineEnd(line)])
	prefix := strings.TrimSpace(string(d.body[d.lineStart(d.line(r.start)):r.start]))
	leadingComma := prefix == ","
	above := d.lineStart(d.above(r.start))
	if (prefix == "" || leadingComma) && (len(rest) == 0 || rest[0] == '#') && !(leadingComma && commaHere) {
		cuts := []splice{{start: above, end: d.lineStart(line + 1)}}
		if hasComma && !commaHere && !leadingComma {
			cuts = append(cuts, splice{start: comma, end: d.spaces(comma + 1)})
		}
		return cuts
	}
	var cuts []splice
	if above < d.lineStart(d.line(r.start)) {
		cuts = append(cuts, splice{start: above, end: d.lineStart(d.line(r.start))})
	}
	entry := splice{start: r.start, end: r.end}
	var following []splice
	if commaHere {
		entry.end = d.spaces(comma + 1)
	} else if hasComma {
		following = []splice{{start: comma, end: d.spaces(comma + 1)}}
	} else if before := d.previous(r.start); d.body[before] == ',' && d.line(before) == d.line(r.start) {
		entry.start = before
	}
	if at := d.spaces(entry.end); d.inComment(at) && !d.keptOn(m, removed, d.line(at)) {
		entry.end = d.lineEnd(d.line(at))
	}
	if entry.end >= d.lineEnd(d.line(entry.end)) {
		entry.start = len(bytes.TrimRight(d.body[:entry.start], " \t"))
	}
	return append(append(cuts, entry), following...)
}

// ordered reports whether the edits lie in the text, one after the other.
func ordered(edits []splice, length int) bool {
	done := 0
	for _, e := range edits {
		if e.start < done || e.end < e.start || e.end > length {
			return false
		}
		done = e.end
	}
	return true
}

// put adds the items after the map's entries, or as its first.
func (d *source) put(m *yaml.Node, braced bool, parent *yaml.Node, items []string) []splice {
	eol := d.eol()
	if len(m.Content) == 0 {
		return d.putFirst(m, braced, parent, items)
	}
	last := len(m.Content) - 2
	if !braced {
		first := d.offset(m.Content[0])
		if d.explicit(m.Content[0]) {
			first = d.previous(first)
		}
		indent := strings.Repeat(" ", first-d.lineStart(d.line(first)))
		at := d.lineEnd(d.entryEnd(m.Content[last], m.Content[last+1]))
		return []splice{{start: at, end: at, text: eol + indent + strings.Join(items, eol+indent)}}
	}
	key := d.offset(m.Content[last])
	end := d.valueEnd(d.offset(m.Content[last+1]))
	comma := d.next(end)
	hasComma := d.body[comma] == ','
	open, closing, _ := d.braces(m)
	if d.line(closing) == d.line(end-1) {
		if hasComma {
			return []splice{{start: comma + 1, end: comma + 1, text: " " + strings.Join(items, ", ") + ","}}
		}
		return []splice{{start: end, end: end, text: ", " + strings.Join(items, ", ")}}
	}
	indent := d.lead(d.line(key))
	if d.line(key) == d.line(open) {
		indent += "  "
	}
	text := eol + indent + strings.Join(items, ","+eol+indent)
	if hasComma {
		at := d.lineEnd(d.line(comma))
		return []splice{{start: at, end: at, text: text + ","}}
	}
	at := d.lineEnd(d.line(end - 1))
	return []splice{{start: end, end: end, text: ","}, {start: at, end: at, text: text}}
}

// putFirst starts a block where the empty braces stand in a block, and else writes inside them.
func (d *source) putFirst(m *yaml.Node, braced bool, parent *yaml.Node, items []string) []splice {
	eol := d.eol()
	open, closing, _ := d.braces(m)
	inner := string(d.body[open+1 : closing])
	if !braced && strings.TrimSpace(inner) == "" && strings.Count(inner, "\n") <= 1 {
		if d.firstOnLine(open) {
			indent := d.lead(d.line(open))
			return []splice{{start: open, end: closing + 1, text: strings.Join(items, eol+indent)}}
		}
		indent := strings.Repeat(" ", parent.Column+1)
		start := len(bytes.TrimRight(d.body[:open], " \t"))
		at := d.lineEnd(d.line(closing))
		return []splice{{start: start, end: closing + 1}, {start: at, end: at, text: eol + indent + strings.Join(items, eol+indent)}}
	}
	if strings.TrimSpace(inner) == "" && !strings.Contains(inner, "\n") {
		return []splice{{start: open + 1, end: closing, text: " " + strings.Join(items, ", ") + " "}}
	}
	if d.firstOnLine(closing) {
		indent := d.lead(d.line(closing)) + "  "
		at := d.lineStart(d.line(closing))
		return []splice{{start: at, end: at, text: indent + strings.Join(items, ","+eol+indent) + eol}}
	}
	return []splice{{start: closing, end: closing, text: " " + strings.Join(items, ", ") + " "}}
}
