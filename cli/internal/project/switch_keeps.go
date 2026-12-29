// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// readsByLine reports whether text is UTF-8 whose lines all end in LF, or all in CRLF.
func readsByLine(text []byte) bool {
	if !utf8.Valid(text) {
		return false
	}
	s := string(text)
	crlf := strings.Count(s, "\r\n")
	if strings.Count(s, "\r") != crlf || strings.ContainsAny(s, "\u0085\u2028\u2029") {
		return false
	}
	return crlf == 0 || crlf == strings.Count(s, "\n")
}

// keepsTheRest reports whether edited holds original's data but for the removed and added clusters, and every comment no removed entry owns; it compares one document of each.
func keepsTheRest(original, edited []byte, removed, added []string) bool {
	var before, after yaml.Node
	if yaml.Unmarshal(original, &before) != nil || yaml.Unmarshal(edited, &after) != nil || len(before.Content) == 0 {
		return false
	}
	clusters := yamledit.Get(before.Content[0], "clusters")
	if clusters == nil {
		return false
	}
	lines := strings.SplitAfter(string(original), "\n")
	owned := ownedLines(lines, clusters, removed)
	left := map[string]int{}
	for _, comment := range comments(string(edited)) {
		left[comment]++
	}
	for line, comment := range comments(string(original)) {
		if owned[line] {
			continue
		}
		if left[comment] == 0 {
			return false
		}
		left[comment]--
	}
	var want []*yaml.Node
	for i := 0; i+1 < len(clusters.Content); i += 2 {
		if !slices.Contains(removed, clusters.Content[i].Value) {
			want = append(want, clusters.Content[i], clusters.Content[i+1])
		}
	}
	for _, c := range added {
		addresses := &yaml.Node{Kind: yaml.SequenceNode}
		entry := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!!str", Value: "addresses"}, addresses}}
		want = append(want, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: c}, entry)
	}
	clusters.Content = want
	return sameData(&before, &after)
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

// ownedLines returns the lines of the removed entries, with the comments directly above them; an entry that shares them has none.
func ownedLines(lines []string, clusters *yaml.Node, removed []string) map[int]bool {
	owned := map[int]bool{}
	for i := 0; i < len(clusters.Content); i += 2 {
		key := clusters.Content[i]
		if !slices.Contains(removed, key.Value) {
			continue
		}
		first, end, ok := entryLines(lines, key.Line-1, key.Column-1)
		if !ok || sharedWithKept(clusters, removed, first, end) {
			continue
		}
		for line := first; line < end; line++ {
			owned[line] = true
		}
	}
	return owned
}

func sharedWithKept(clusters *yaml.Node, removed []string, first, end int) bool {
	for i := 0; i < len(clusters.Content); i += 2 {
		key := clusters.Content[i]
		if !slices.Contains(removed, key.Value) && key.Line-1 >= first && key.Line-1 < end {
			return true
		}
	}
	return false
}

// comments returns the comment of each line of text that has one, by the line's index.
func comments(text string) map[int]string {
	found := map[int]string{}
	var quote byte
	for n, line := range strings.Split(text, "\n") {
		for i := 0; i < len(line); i++ {
			switch c := line[i]; {
			case quote == '"' && c == '\\':
				i++
			case quote == '\'' && c == '\'' && i+1 < len(line) && line[i+1] == '\'':
				i++
			case quote != 0:
				if c == quote {
					quote = 0
				}
			case (c == '"' || c == '\'') && (i == 0 || strings.IndexByte(" \t[{,:", line[i-1]) >= 0):
				quote = c
			case c == '#' && (i == 0 || strings.IndexByte(" \t]},\"'", line[i-1]) >= 0):
				found[n] = strings.TrimRight(line[i:], " \t\r")
				i = len(line)
			}
		}
	}
	return found
}
