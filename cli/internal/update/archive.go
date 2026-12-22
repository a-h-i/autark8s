// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

const archiveTool = "autark8s-tools"

func archiveKey(path []string) bool {
	return len(path) >= 2 && (path[0] == "tools" || path[0] == "tool_alias") && path[1] == archiveTool
}

// useAdopterList moves mise.toml's include to mise/adopter.toml and removes the tools archive. It returns the file when it changed it.
func useAdopterList(root string) ([]string, error) {
	path := filepath.Join(root, miseFile)
	doc, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out, err := adopterLayout(doc)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", miseFile, err)
	}
	if bytes.Equal(out, doc) {
		return nil, nil
	}
	return []string{miseFile}, os.WriteFile(path, out, 0o644)
}

func adopterLayout(doc []byte) ([]byte, error) {
	included, err := includeAdopterList(doc)
	if err != nil {
		return nil, err
	}
	out, err := removeArchive(included)
	if err != nil || bytes.Equal(out, doc) {
		return out, err
	}
	// The archive's entries must still stand when its comments go: they say which comments are about it.
	uncommented, err := removeArchiveComments(included)
	if err != nil {
		return nil, err
	}
	return removeArchive(uncommented)
}

func includeAdopterList(doc []byte) ([]byte, error) {
	strs, err := tomlStrings(doc)
	if err != nil {
		return nil, err
	}
	for _, v := range strs {
		if slices.Equal(v.path, []string{"include"}) && isReleaseInclude(v.value) {
			value := strings.Replace(v.value, platformInclude+toolsFolderTail, platformInclude+adopterList, 1)
			return slices.Concat(doc[:v.start], []byte(value), doc[v.end:]), nil
		}
	}
	return doc, nil
}

// Remove TOML expressions by byte range so local formatting and neighbouring comments survive.
func removeArchive(doc []byte) ([]byte, error) {
	var parser unstable.Parser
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
				cuts = append(cuts, wholeLines(doc, keys.Node().Raw))
			}
		case unstable.KeyValue:
			path := slices.Concat(table, keyPath(n))
			if archiveKey(path) {
				cuts = append(cuts, wholeLines(doc, n.Raw))
			} else {
				cuts = append(cuts, archiveOptions(doc, path, n.Value())...)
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
		doc = slices.Concat(doc[:start], doc[end:])
	}
	var config map[string]any
	if err := toml.Unmarshal(doc, &config); err != nil {
		return nil, err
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
