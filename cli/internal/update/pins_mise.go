// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// pins_mise.go finds the pins in mise.toml: the tools include, the autark8s and autark8s-tools
// versions, and the release named in the header comment.

package update

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2/unstable"

	"github.com/a-h-i/autark8s/cli/internal/release"
)

const miseFile = "mise.toml"

const (
	platformInclude = "autark8s.git//"
	adopterList     = "mise/adopter.toml"
	toolsFolderTail = "autark8s-tools/mise.toml"
)

// tomlString is a string value of a TOML document, at a path of keys.
type tomlString struct {
	path       []string
	value      string
	start, end int // the string's content, between its quotes
}

// tomlStrings lists every string of the document that is a value of a key, or an element of an array
// value, with the key's path; array elements carry the array's path.
func tomlStrings(doc []byte) ([]tomlString, error) {
	var p unstable.Parser
	p.Reset(doc)
	var out []tomlString
	var table []string
	var visit func(path []string, n *unstable.Node)
	visit = func(path []string, n *unstable.Node) {
		switch n.Kind {
		case unstable.String:
			r := n.Raw
			start, end := int(r.Offset), int(r.Offset+r.Length)
			// A basic or literal string has its quote on each side.
			out = append(out, tomlString{path: path, value: string(n.Data), start: start + 1, end: end - 1})
		case unstable.Array:
			for it := n.Children(); it.Next(); {
				visit(path, it.Node())
			}
		case unstable.InlineTable:
			for it := n.Children(); it.Next(); {
				kv := it.Node()
				visit(slices.Concat(path, keyPath(kv)), kv.Value())
			}
		}
	}
	for p.NextExpression() {
		e := p.Expression()
		switch e.Kind {
		case unstable.Table, unstable.ArrayTable:
			table = keyPath(e)
		case unstable.KeyValue:
			visit(slices.Concat(table, keyPath(e)), e.Value())
		}
	}
	return out, p.Error()
}

// keyPath returns the dotted key of a table header or a key-value, as its parts.
func keyPath(n *unstable.Node) []string {
	var path []string
	for it := n.Key(); it.Next(); {
		path = append(path, string(it.Node().Data))
	}
	return path
}

// scanMise reads mise.toml's pins: the include of the tools' mise.toml and the versions of autark8s and
// autark8s-tools.
func (s *pinSet) scanMise() error {
	doc, err := s.read(miseFile)
	if err != nil {
		return err
	}
	strs, err := tomlStrings(doc)
	if err != nil {
		return fmt.Errorf("%s: %w", miseFile, err)
	}
	versions := map[string]bool{}
	managed, legacy := false, false
	s.scanMiseComment(doc)
	for _, v := range strs {
		switch {
		case slices.Equal(v.path, []string{"include"}) && isReleaseInclude(v.value):
			if managed {
				return fmt.Errorf("%s has competing autark8s includes", miseFile)
			}
			managed = true
			legacy = strings.Contains(v.value, platformInclude+toolsFolderTail)
			ref := release.QueryValue(v.value, "ref")
			if ref == "" {
				return fmt.Errorf("%s: the include %q has no ?ref=", miseFile, v.value)
			}
			s.add(pin{file: miseFile, name: "include", release: ref, start: v.start, end: v.end,
				render: func(tag string, _ release.Digests) (string, error) {
					value := v.value
					if usesAdopterList(tag) {
						value = strings.Replace(value, platformInclude+toolsFolderTail, platformInclude+adopterList, 1)
					}
					return release.SetQuery(value, "ref", tag)
				}})
		case slices.Equal(v.path, []string{"include"}) && !strings.Contains(v.value, "://") && !strings.HasPrefix(v.value, "git::") && (strings.HasSuffix(v.value, toolsFolderTail) || strings.HasSuffix(v.value, adopterList)):
			s.add(pin{file: miseFile, name: "include " + v.value, folder: true})
		case len(v.path) == 3 && v.path[0] == "tools" && v.path[2] == "version" && isPlatformTool(v.path[1]),
			len(v.path) == 2 && v.path[0] == "tools" && isPlatformTool(v.path[1]):
			versions[v.path[1]] = true
			s.add(pin{file: miseFile, name: "tools." + v.path[1], release: v.value, start: v.start, end: v.end,
				render: func(tag string, _ release.Digests) (string, error) { return tag, nil }})
		}
	}
	if !managed && len(s.folders()) == 0 {
		return fmt.Errorf("%s has no autark8s release include", miseFile)
	}
	required := []string{"autark8s"}
	if legacy {
		required = append(required, "autark8s-tools")
	}
	for _, tool := range required {
		if !versions[tool] && len(s.folders()) == 0 {
			return fmt.Errorf("%s pins no version of %s", miseFile, tool)
		}
	}
	return nil
}

// isPlatformTool says whether the tool is one the platform's release provides.
func isPlatformTool(name string) bool { return name == "autark8s" || name == "autark8s-tools" }

// headerComment is the start of the header comment above the include; the release follows it.
const headerComment = "# The tools the autark8s scripts run, as release "

var headerRelease = regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(headerComment) + `(v[^ ]+) pins them\.`)

// scanMiseComment adds the release the header comment above the include names, a pin without a release of its own.
func (s *pinSet) scanMiseComment(doc []byte) {
	m := headerRelease.FindSubmatchIndex(doc)
	if m == nil {
		return
	}
	s.add(pin{file: miseFile, name: "header comment", start: m[2], end: m[3],
		render: func(tag string, _ release.Digests) (string, error) { return tag, nil }})
}

func isReleaseInclude(value string) bool {
	path, _, _ := strings.Cut(value, "?")
	return strings.HasSuffix(path, platformInclude+toolsFolderTail) || strings.HasSuffix(path, platformInclude+adopterList)
}
