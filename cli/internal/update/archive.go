// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// archive.go removes what older releases wrote in mise.toml for their tools: the include of the release's list and the tools archive.

package update

import (
	"bytes"
	"slices"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

const archiveTool = "autark8s-tools"

func archiveKey(path []string) bool {
	return len(path) >= 2 && (path[0] == "tools" || path[0] == "tool_alias") && path[1] == archiveTool
}

// retired says whether the entry is the platform's include or the tools archive, which the CLI's own pins replace.
func retired(path []string, value *unstable.Node) bool {
	if archiveKey(path) {
		return true
	}
	if value == nil || value.Kind != unstable.String {
		return false
	}
	return slices.Equal(path, []string{"include"}) && isReleaseInclude(string(value.Data)) ||
		slices.Equal(path, releaseAgeExempt) && string(value.Data) == archiveTool
}

var releaseAgeExempt = []string{"settings", "minimum_release_age_excludes"}

// removeRetired removes the platform's include, the tools archive and the comments about them.
func removeRetired(doc []byte) ([]byte, error) {
	out, err := removeEntries(doc, retired)
	if err != nil || bytes.Equal(out, doc) {
		return doc, err
	}
	// The entries must still stand when their comments go: they say which comments are about them.
	uncommented, err := removeArchiveComments(doc)
	if err != nil {
		return nil, err
	}
	if out, err = removeEntries(uncommented, retired); err != nil {
		return nil, err
	}
	var config struct{ Include any }
	if err := toml.Unmarshal(out, &config); err != nil {
		return nil, err
	}
	if left, ok := config.Include.([]any); ok && len(left) == 0 {
		return removeEntries(out, func(path []string, _ *unstable.Node) bool { return slices.Equal(path, []string{"include"}) })
	}
	return out, nil
}

// removeEntries removes the tables, keys and array elements that gone picks by path and value; a table has no value.
// It cuts byte ranges, so the rest keeps its formatting and comments.
func removeEntries(doc []byte, gone func(path []string, value *unstable.Node) bool) ([]byte, error) {
	var parser unstable.Parser
	parser.Reset(doc)
	var table []string
	var cuts []unstable.Range
	for parser.NextExpression() {
		n := parser.Expression()
		switch n.Kind {
		case unstable.Table, unstable.ArrayTable:
			table = keyPath(n)
			if gone(table, nil) {
				keys := n.Key()
				keys.Next()
				cuts = append(cuts, wholeLines(doc, keys.Node().Raw))
			}
		case unstable.KeyValue:
			path := slices.Concat(table, keyPath(n))
			if gone(path, n.Value()) {
				cuts = append(cuts, wholeLines(doc, n.Raw))
			} else {
				cuts = append(cuts, nestedCuts(doc, path, n.Value(), gone)...)
			}
		}
	}
	if err := parser.Error(); err != nil {
		return nil, err
	}
	for i, cut := range slices.Backward(cuts) {
		start, end := int(cut.Offset), int(cut.Offset+cut.Length)
		if i > 0 {
			// The item before, cut too, has taken the comma between them.
			start = max(start, int(cuts[i-1].Offset+cuts[i-1].Length))
		}
		lineStart, stop := bytes.LastIndexByte(doc[:start], '\n')+1, lineEnd(doc, end)
		if len(bytes.TrimSpace(doc[lineStart:start])) == 0 && len(bytes.TrimSpace(doc[end:stop])) == 0 {
			start, end = lineStart, min(stop+1, len(doc))
		}
		doc = slices.Concat(doc[:start], doc[end:])
	}
	return doc, nil
}

// wholeLines widens the range of a table header or a key-value to its lines, with their indent and trailing comment.
func wholeLines(doc []byte, r unstable.Range) unstable.Range {
	start := bytes.LastIndexByte(doc[:r.Offset], '\n') + 1
	end := int(r.Offset + r.Length)
	rest, _, _ := bytes.Cut(doc[end:], []byte{'\n'})
	return unstable.Range{Offset: uint32(start), Length: uint32(end + len(rest) - start)}
}

// nestedCuts finds what gone picks inside a value: the keys of its inline tables and the elements of its arrays.
func nestedCuts(doc []byte, path []string, n *unstable.Node, gone func([]string, *unstable.Node) bool) []unstable.Range {
	var cuts []unstable.Range
	switch n.Kind {
	case unstable.InlineTable:
		for it := n.Children(); it.Next(); {
			kv := it.Node()
			if kv.Kind != unstable.KeyValue {
				continue
			}
			child := slices.Concat(path, keyPath(kv))
			if gone(child, kv.Value()) {
				cuts = append(cuts, listItem(doc, kv.Raw))
			} else {
				cuts = append(cuts, nestedCuts(doc, child, kv.Value(), gone)...)
			}
		}
	case unstable.Array:
		for it := n.Children(); it.Next(); {
			if v := it.Node(); gone(path, v) {
				cuts = append(cuts, listItem(doc, v.Raw))
			}
		}
	}
	return cuts
}

// listItem widens an item's range to the comma after it, or to the one before it when it is the last.
func listItem(doc []byte, r unstable.Range) unstable.Range {
	end := int(r.Offset + r.Length)
	next := bytes.TrimLeft(doc[end:], " \t")
	if len(next) > 0 && next[0] == ',' {
		r.Length = uint32(len(doc)-len(next)+1) - r.Offset
		return r
	}
	prev := bytes.TrimRight(doc[:r.Offset], " \t")
	if len(prev) > 0 && prev[len(prev)-1] == ',' {
		r.Offset = uint32(len(prev) - 1)
		r.Length = uint32(end) - r.Offset
	}
	return r
}
