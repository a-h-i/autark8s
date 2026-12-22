// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// embedded_tools.go writes the tool pins the CLI carries, in the mise.toml `autark8s init` writes, into a project's mise.toml.

package update

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"

	"github.com/a-h-i/autark8s/cli/internal/project"
)

// managedTool is a tool the CLI pins: its definition, and that definition's text in the starter with the comments above it.
type managedTool struct {
	name  string
	value any
	text  string
}

// misePins is what the CLI pins in mise.toml: mise's own minimum version and the tools, in the starter's order.
type misePins struct {
	minVersion string
	tools      []managedTool
}

type miseDocument struct {
	MinVersion any            `toml:"min_version"`
	Tools      map[string]any `toml:"tools"`
}

// useEmbeddedTools sets the CLI's tool pins in mise.toml and removes what they replace. It returns the file when it changed it.
func useEmbeddedTools(root, version string) ([]string, error) {
	starter, err := project.MiseFile(project.Tools{Release: version})
	if err != nil {
		return nil, err
	}
	pins, err := readMisePins(starter)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(root, miseFile)
	doc, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out, err := pins.set(doc)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", miseFile, err)
	}
	if bytes.Equal(out, doc) {
		return nil, nil
	}
	return []string{miseFile}, os.WriteFile(path, out, 0o644)
}

// readMisePins reads the pins of the starter's mise.toml. The CLI's own pin is left out: it moves with the release.
func readMisePins(starter []byte) (misePins, error) {
	var config miseDocument
	if err := toml.Unmarshal(starter, &config); err != nil {
		return misePins{}, err
	}
	minVersion, _ := config.MinVersion.(string)
	pins := misePins{minVersion: minVersion}
	parser := unstable.Parser{KeepComments: true}
	parser.Reset(starter)
	var table []string
	comments, last := -1, -1 // where the comments above the entry start, and where the last tool's text does
	for parser.NextExpression() {
		n := parser.Expression()
		at := n.Raw
		path := table
		switch n.Kind {
		case unstable.Comment:
			if comments < 0 {
				comments = int(wholeLines(starter, at).Offset)
			}
			continue
		case unstable.Table:
			table = keyPath(n)
			path = table
			keys := n.Key()
			keys.Next()
			at = keys.Node().Raw
		case unstable.KeyValue:
			path = slices.Concat(table, keyPath(n))
		}
		lines := wholeLines(starter, at)
		start, end := int(lines.Offset), int(lines.Offset+lines.Length)
		if comments >= 0 {
			start = comments
		}
		comments = -1
		if len(path) < 2 || path[0] != "tools" || isPlatformTool(path[1]) {
			continue
		}
		if count := len(pins.tools); count > 0 && pins.tools[count-1].name == path[1] {
			pins.tools[count-1].text = string(starter[last:end])
			continue
		}
		last = start
		pins.tools = append(pins.tools, managedTool{name: path[1], value: config.Tools[path[1]], text: string(starter[start:end])})
	}
	return pins, parser.Error()
}

// set returns doc with every pin at the CLI's own value, whatever the project had, and everything else as it was.
func (p misePins) set(doc []byte) ([]byte, error) {
	doc, err := p.setMinVersion(doc)
	if err != nil {
		return nil, err
	}
	if doc, err = removeRetired(doc); err != nil {
		return nil, err
	}
	for _, tool := range p.tools {
		if doc, err = tool.set(doc); err != nil {
			return nil, err
		}
	}
	return doc, p.check(doc)
}

// check refuses a document that does not hold the pins as mise will read them.
func (p misePins) check(doc []byte) error {
	var config miseDocument
	if err := toml.Unmarshal(doc, &config); err != nil {
		return err
	}
	if config.MinVersion != p.minVersion {
		return errors.New("could not set min_version")
	}
	for _, tool := range p.tools {
		if !reflect.DeepEqual(config.Tools[tool.name], tool.value) {
			return fmt.Errorf("could not set tools.%q to the release's pin", tool.name)
		}
	}
	return nil
}

func (p misePins) setMinVersion(doc []byte) ([]byte, error) {
	path := []string{"min_version"}
	out, done, err := setString(doc, path, p.minVersion)
	if err != nil || done {
		return out, err
	}
	out, err = removeEntries(doc, func(at []string, _ *unstable.Node) bool { return at[0] == path[0] })
	if err != nil {
		return nil, err
	}
	places, err := findPlaces(out)
	if err != nil {
		return nil, err
	}
	line := fmt.Sprintf("min_version = %q", p.minVersion)
	if places.root < 0 {
		return slices.Concat([]byte(line+"\n\n"), out), nil
	}
	return insertLines(out, places.root, line), nil
}

// set returns doc with the tool as the starter defines it. A pin that is a plain version keeps its line and its comments.
func (t managedTool) set(doc []byte) ([]byte, error) {
	var config miseDocument
	if err := toml.Unmarshal(doc, &config); err != nil {
		return nil, err
	}
	if reflect.DeepEqual(config.Tools[t.name], t.value) {
		return doc, nil
	}
	path := []string{"tools", t.name}
	version, plain := t.value.(string)
	if plain {
		out, done, err := setString(doc, path, version)
		if err != nil || done {
			return out, err
		}
	}
	doc, err := removeEntries(doc, func(at []string, _ *unstable.Node) bool { return len(at) >= 2 && slices.Equal(at[:2], path) })
	if err != nil {
		return nil, err
	}
	places, err := findPlaces(doc)
	if err != nil {
		return nil, err
	}
	switch {
	case !plain && places.tools >= 0:
		return insertLines(doc, places.tools, "\n"+t.text), nil
	case !plain:
		return insertLines(doc, len(doc), "\n"+t.text), nil
	case places.tools >= 0:
		return insertLines(doc, places.tools, t.text), nil
	case places.dotted >= 0:
		return insertLines(doc, places.dotted, fmt.Sprintf("tools.%q = %q", t.name, version)), nil
	default:
		return insertLines(doc, len(doc), "\n[tools]\n"+t.text), nil
	}
}

// setString replaces the string at path, between its quotes. It returns whether the value there is one.
func setString(doc []byte, path []string, value string) ([]byte, bool, error) {
	var parser unstable.Parser
	parser.Reset(doc)
	var table []string
	for parser.NextExpression() {
		n := parser.Expression()
		switch n.Kind {
		case unstable.Table, unstable.ArrayTable:
			table = keyPath(n)
		case unstable.KeyValue:
			if v := n.Value(); v.Kind == unstable.String && slices.Equal(slices.Concat(table, keyPath(n)), path) {
				start, end := int(v.Raw.Offset), int(v.Raw.Offset+v.Raw.Length)
				return slices.Concat(doc[:start], fmt.Appendf(nil, "%q", value), doc[end:]), true, nil
			}
		}
	}
	return doc, false, parser.Error()
}

// places are the ends of the lines after which entries go, -1 where the document has none: the keys above the
// first table, the [tools] table, and the keys above the first table that begin with tools.
type places struct{ root, tools, dotted int }

func findPlaces(doc []byte) (places, error) {
	at := places{-1, -1, -1}
	var parser unstable.Parser
	parser.Reset(doc)
	var table []string
	for parser.NextExpression() {
		n := parser.Expression()
		switch n.Kind {
		case unstable.Table, unstable.ArrayTable:
			table = keyPath(n)
			if slices.Equal(table, []string{"tools"}) {
				keys := n.Key()
				keys.Next()
				at.tools = lineEnd(doc, int(keys.Node().Raw.Offset))
			}
		case unstable.KeyValue:
			end := lineEnd(doc, int(n.Raw.Offset+n.Raw.Length))
			if slices.Equal(table, []string{"tools"}) {
				at.tools = end
			}
			if len(table) == 0 {
				at.root = end
				path := keyPath(n)
				if slices.Equal(path, []string{"tools"}) {
					return at, errors.New("tools is an inline table: write it as a [tools] table")
				}
				if path[0] == "tools" {
					at.dotted = end
				}
			}
		}
	}
	return at, parser.Error()
}

// insertLines puts text on lines of its own after the line that ends at offset.
func insertLines(doc []byte, offset int, text string) []byte {
	if offset == len(doc) {
		return slices.Concat(bytes.TrimRight(doc, "\n"), []byte("\n"+text+"\n"))
	}
	return slices.Concat(doc[:offset], []byte("\n"+text), doc[offset:])
}
