// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// archive_comments.go removes the comments of mise.toml that describe the tools archive, by where they stand and what they mention.

package update

import (
	"bytes"
	"regexp"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2/unstable"
)

// commentLines is a run of whole-line comments that read as one text, and the bytes it takes, without its last newline.
type commentLines struct {
	start, end int
	text       string
}

// removeArchiveComments removes each sentence about the archive from the comments above the entries that held it.
func removeArchiveComments(doc []byte) ([]byte, error) {
	parser := unstable.Parser{KeepComments: true}
	parser.Reset(doc)
	var table []string
	var above, obsolete []commentLines
	for parser.NextExpression() {
		n := parser.Expression()
		var path []string
		switch n.Kind {
		case unstable.Comment:
			above = addComment(doc, above, n.Raw)
			continue
		case unstable.Table, unstable.ArrayTable:
			table = keyPath(n)
			path = table
		case unstable.KeyValue:
			path = slices.Concat(table, keyPath(n))
			if archiveKey(table) {
				obsolete = append(obsolete, withoutText(above)...)
				above = nil
			}
		}
		for _, c := range above {
			if kept, removed := withoutArchive(c.text, path); removed {
				c.text = kept
				obsolete = append(obsolete, c)
			}
		}
		above = nil
	}
	if err := parser.Error(); err != nil {
		return nil, err
	}
	for _, c := range slices.Backward(obsolete) {
		if c.text != "" {
			doc = slices.Concat(doc[:c.start], []byte("# "+c.text), doc[c.end:])
			continue
		}
		doc = slices.Concat(doc[:c.start], bytes.TrimPrefix(doc[c.end:], []byte{'\n'}))
	}
	return doc, nil
}

var (
	sentenceEnd = regexp.MustCompile(`[.!?]$`)
	// A line that opens with a capitalized word or a bullet starts a text of its own; other lines may continue the one above.
	textStart = regexp.MustCompile(`^([A-Z][a-z]|[-*] )`)
	sentence  = regexp.MustCompile(`.+?([.!?](\s+|$)|$)`)
	word      = regexp.MustCompile(`[a-z0-9]+(-[a-z0-9]+)*`)
)

// addComment adds a comment that has its line to itself to the texts above an entry, joined to the last one when it continues it.
func addComment(doc []byte, above []commentLines, r unstable.Range) []commentLines {
	start, end := int(r.Offset), int(r.Offset+r.Length)
	lineStart := bytes.LastIndexByte(doc[:start], '\n') + 1
	if len(bytes.TrimSpace(doc[lineStart:start])) > 0 {
		return above
	}
	text := strings.TrimSpace(strings.TrimLeft(string(doc[start:end]), "#"))
	if len(above) > 0 {
		last := &above[len(above)-1]
		adjacent := last.end+1 == lineStart
		if adjacent && !sentenceEnd.MatchString(last.text) && !textStart.MatchString(text) {
			last.end, last.text = end, strings.TrimSpace(last.text+" "+text)
			return above
		}
	}
	return append(above, commentLines{start: lineStart, end: end, text: text})
}

func withoutText(comments []commentLines) []commentLines {
	out := slices.Clone(comments)
	for i := range out {
		out[i].text = ""
	}
	return out
}

// withoutArchive returns the text of a comment above the entry at path without its sentences about the archive, and whether it had any.
func withoutArchive(text string, path []string) (kept string, removed bool) {
	include := slices.Equal(path, []string{"include"})
	alias := slices.Equal(path, []string{"tool_alias"})
	platformTool := len(path) >= 2 && (path[0] == "tools" || path[0] == "tool_alias") && isPlatformTool(path[1])
	if !include && !alias && !platformTool {
		return text, false
	}
	var rest []string
	for _, s := range sentence.FindAllString(text, -1) {
		if aboutArchive(s, include) {
			removed = true
		} else {
			rest = append(rest, strings.TrimSpace(s))
		}
	}
	return strings.Join(rest, " "), removed
}

// aboutArchive says whether a sentence describes the archive, the tools of its scripts or the two pins it needed.
func aboutArchive(sentence string, aboveInclude bool) bool {
	words := word.FindAllString(strings.ToLower(sentence), -1)
	mentions := func(any ...string) bool {
		return slices.ContainsFunc(any, func(w string) bool { return slices.Contains(words, w) })
	}
	archive := mentions(archiveTool) || mentions("archive", "archives") && mentions("autark8s", "cli", "scripts", "release")
	scripts := mentions("autark8s") && mentions("scripts") && mentions("tools", "checks")
	if aboveInclude {
		overrides := mentions("pin") && mentions("tools") && mentions("wins")
		return archive || scripts || overrides
	}
	twoPins := mentions("both") && mentions("release", "include", "version", "versions", "pin", "pins")
	return archive || scripts || twoPins
}
