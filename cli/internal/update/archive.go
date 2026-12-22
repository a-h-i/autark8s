// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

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

// Remove TOML expressions by byte range so local formatting and neighbouring comments survive.
func removeArchive(doc []byte) ([]byte, error) {
	parser := unstable.Parser{KeepComments: true}
	parser.Reset(doc)
	var table []string
	var cuts []unstable.Range
	for parser.NextExpression() {
		n := parser.Expression()
		switch n.Kind {
		case unstable.Table, unstable.ArrayTable:
			table = keyPath(n)
			if archiveKey(table) {
				keys := n.Key()
				keys.Next()
				off := int(keys.Node().Raw.Offset)
				start := bytes.LastIndexByte(doc[:off], '\n') + 1
				line, _, _ := bytes.Cut(doc[off:], []byte{'\n'})
				cuts = append(cuts, parser.Range(doc[start:off+len(line)]))
			}
		case unstable.KeyValue:
			path := slices.Concat(table, keyPath(n))
			if archiveKey(path) {
				cuts = append(cuts, n.Raw)
			} else {
				cuts = append(cuts, archiveOptions(doc, path, n.Value())...)
			}
		case unstable.Comment:
			comment := string(parser.Raw(n.Raw))
			if headerRelease.MatchString(comment) || comment == "# The autark8s CLI and the autark8s scripts and checks: two archives of one release." || comment == "# Keep both on the release the include above names." {
				cuts = append(cuts, n.Raw)
			}
		}
	}
	if err := parser.Error(); err != nil {
		return nil, err
	}
	for _, cut := range slices.Backward(cuts) {
		start, end := int(cut.Offset), int(cut.Offset+cut.Length)
		if (start == 0 || doc[start-1] == '\n') && end < len(doc) && doc[end] == '\n' {
			end++
		}
		doc = slices.Delete(doc, start, end)
	}
	var config map[string]any
	if err := toml.Unmarshal(doc, &config); err != nil {
		return nil, err
	}
	return doc, nil
}

func archiveOptions(doc []byte, path []string, n *unstable.Node) []unstable.Range {
	var cuts []unstable.Range
	switch n.Kind {
	case unstable.InlineTable:
		for it := n.Children(); it.Next(); {
			kv := it.Node()
			if kv.Kind != unstable.KeyValue {
				continue
			}
			child := slices.Concat(path, keyPath(kv))
			if archiveKey(child) {
				cuts = append(cuts, listItem(doc, kv.Raw, true))
			} else {
				cuts = append(cuts, archiveOptions(doc, child, kv.Value())...)
			}
		}
	case unstable.Array:
		if slices.Equal(path, []string{"settings", "minimum_release_age_excludes"}) {
			for it := n.Children(); it.Next(); {
				v := it.Node()
				if v.Kind == unstable.String && string(v.Data) == archiveTool {
					cuts = append(cuts, listItem(doc, v.Raw, false))
				}
			}
		}
	}
	return cuts
}

func listItem(doc []byte, r unstable.Range, inlineTable bool) unstable.Range {
	end := int(r.Offset + r.Length)
	next := bytes.TrimLeft(doc[end:], " \t")
	if len(next) > 0 && next[0] == ',' {
		r.Length = uint32(len(doc)-len(next)+1) - r.Offset
	} else if inlineTable {
		prev := bytes.TrimRight(doc[:r.Offset], " \t")
		if len(prev) > 0 && prev[len(prev)-1] == ',' {
			r.Offset = uint32(len(prev) - 1)
			r.Length = uint32(end) - r.Offset
		}
	}
	return r
}
