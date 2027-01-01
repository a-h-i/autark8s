// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// merge_owners.go marks each line of a merge with what it belongs to, so that git does not match it to an equal line elsewhere.

package update

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"
)

var (
	ownerMark       = regexp.MustCompile(`(?m)^\x01[0-9a-f]{16}`)
	trailingComment = regexp.MustCompile(`\s#[^"']*$`)
)

// markOwners puts a mark of fixed length before each line of the texts, equal for lines of the same owner. The owner is
// the nearest list item the line is indented below, and each other line above it in the indentation that every text has.
func markOwners(texts ...string) []string {
	parsed := make([][]ownedLine, len(texts))
	repeated := map[string]bool{}
	for i, text := range texts {
		parsed[i] = parseLines(text)
		seen := map[string]bool{}
		for _, l := range parsed[i] {
			repeated[l.name] = repeated[l.name] || seen[l.name]
			seen[l.name] = true
		}
	}
	in := map[string]int{}
	for i, lines := range parsed {
		nameItems(lines, repeated)
		for _, l := range lines {
			if in[l.name] == i {
				in[l.name]++
			}
		}
	}
	marked := make([]string, len(texts))
	for i, lines := range parsed {
		marked[i] = markLines(lines, func(name string) bool { return in[name] == len(texts) })
	}
	return marked
}

func withoutMarks(text string) string { return ownerMark.ReplaceAllString(text, "") }

// ownedLine is a line and the name it has as an owner, which is empty for a blank line and a comment.
type ownedLine struct {
	text, name string
	indent     int
}

func (l ownedLine) startsItem() bool { return l.name == "-" || strings.HasPrefix(l.name, "- ") }

func parseLines(text string) []ownedLine {
	var out []ownedLine
	for line := range strings.Lines(text) {
		name := strings.TrimSpace(line)
		if strings.HasPrefix(name, "#") {
			name = ""
		}
		out = append(out, ownedLine{
			text: line, name: strings.TrimSpace(trailingComment.ReplaceAllString(name, "")),
			indent: len(line) - len(strings.TrimLeft(line, " \t")),
		})
	}
	return out
}

// nameItems adds the item's next line to the name of a list item whose first line is repeated.
func nameItems(lines []ownedLine, repeated map[string]bool) {
	next := ""
	for i := len(lines) - 1; i >= 0; i-- {
		first := lines[i].name
		if lines[i].startsItem() && repeated[first] {
			lines[i].name += "\n" + next
		}
		if first != "" {
			next = first
		}
	}
}

// markLines marks each line of one text. A comment belongs to what is above it in the indentation and owns nothing.
func markLines(lines []ownedLine, shared func(name string) bool) string {
	var above []ownedLine
	var out strings.Builder
	for _, l := range lines {
		owner, inItem := "", false
		for i := len(above) - 1; i >= 0; i-- {
			if above[i].indent >= l.indent {
				continue
			}
			nearestItem := !inItem && above[i].startsItem()
			inItem = inItem || nearestItem
			if nearestItem || shared(above[i].name) {
				owner += above[i].name + "\n"
			}
		}
		fmt.Fprintf(&out, "\x01%.8x%s", sha256.Sum256([]byte(owner)), l.text)
		if l.name == "" {
			continue
		}
		for len(above) > 0 && above[len(above)-1].indent >= l.indent {
			above = above[:len(above)-1]
		}
		above = append(above, l)
	}
	return out.String()
}
