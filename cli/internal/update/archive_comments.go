// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// archive_comments.go removes the comments `autark8s init` wrote about the tools archive from mise.toml, rewrapped or lightly edited ones too.

package update

import (
	"bytes"
	"regexp"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2/unstable"
)

// archiveComments match the whole text of a comment, so one that says anything more stays.
var archiveComments = []*regexp.Regexp{
	regexp.MustCompile(`(?i)^(the )?tools (for )?the autark8s scripts( and checks)?( run)?,? as release v\S+ pins them\.?( a pin in \[tools\] below wins\.?)?$`),
	regexp.MustCompile(`(?i)^the (autark8s )?cli and the (autark8s )?scripts( and checks)?\W+(\w+ ){0,3}(two|separate) archives( of one release)?\.?$`),
	regexp.MustCompile(`(?i)^keep both (\w+ ){0,4}(release|version) (of )?the include( above)?( names)?\.?$`),
}

// commentLine is a comment that has its line to itself: the line's bytes, without its newline, and its text.
type commentLine struct {
	start, end int
	text       string
}

// removeArchiveComments removes the archive's comments from above the include and the platform's tools.
func removeArchiveComments(doc []byte) ([]byte, error) {
	parser := unstable.Parser{KeepComments: true}
	parser.Reset(doc)
	var table []string
	var above, obsolete []commentLine
	for parser.NextExpression() {
		n := parser.Expression()
		path := table
		switch n.Kind {
		case unstable.Comment:
			lines := wholeLines(doc, n.Raw)
			start, end := int(lines.Offset), int(lines.Offset+lines.Length)
			line := strings.TrimSpace(string(doc[start:end]))
			if strings.HasPrefix(line, "#") {
				above = append(above, commentLine{start, end, strings.TrimLeft(line, "#")})
			}
			continue
		case unstable.Table, unstable.ArrayTable:
			table = keyPath(n)
			path = table
		case unstable.KeyValue:
			path = slices.Concat(table, keyPath(n))
		}
		if besideArchive(path) {
			obsolete = append(obsolete, aboutArchive(above)...)
		}
		above = nil
	}
	if err := parser.Error(); err != nil {
		return nil, err
	}
	for _, c := range slices.Backward(obsolete) {
		doc = slices.Concat(doc[:c.start], bytes.TrimPrefix(doc[c.end:], []byte{'\n'}))
	}
	return doc, nil
}

// besideArchive says whether the entry is one `autark8s init` wrote a comment about the archive above, or the archive's own.
func besideArchive(path []string) bool {
	if len(path) == 1 {
		return path[0] == "include" || path[0] == "tool_alias"
	}
	return len(path) > 1 && (path[0] == "tools" || path[0] == "tool_alias") && isPlatformTool(path[1])
}

// aboutArchive returns the lines that together read as one of archiveComments.
func aboutArchive(lines []commentLine) []commentLine {
	var found []commentLine
	for first := 0; first < len(lines); first++ {
		for last := len(lines) - 1; last >= first; last-- {
			if isArchiveComment(lines[first : last+1]) {
				found = append(found, lines[first:last+1]...)
				first = last
				break
			}
		}
	}
	return found
}

func isArchiveComment(lines []commentLine) bool {
	var words []string
	for i, line := range lines {
		if i > 0 && line.start != lines[i-1].end+1 {
			return false
		}
		words = append(words, strings.Fields(line.text)...)
	}
	text := strings.Join(words, " ")
	return slices.ContainsFunc(archiveComments, func(r *regexp.Regexp) bool { return r.MatchString(text) })
}
