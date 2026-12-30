// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// misesetting.go holds the step that writes a key into mise.toml's [settings] without touching anything else.

package update

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/pelletier/go-toml/v2/unstable"

	"github.com/a-h-i/autark8s/cli/internal/textfile"
)

// MiseSetting writes Key = Value, with the Comment line above it, into mise.toml's settings in the form they have: [settings],
// dotted keys or an inline table, else a new [settings] at the end. A project whose mise.toml has the key keeps it as it is.
type MiseSetting struct {
	// Key is the setting's name, Value its TOML text and Comment its comment line, with the #.
	Key, Value, Comment string
}

// Apply writes the setting where it is missing and returns mise.toml, or nothing when the file has it.
func (m MiseSetting) Apply(env Env) ([]string, error) {
	path := filepath.Join(env.Root, miseFile)
	doc, err := textfile.Read(path)
	if err != nil {
		return nil, err
	}
	at, found, form, err := m.place(doc)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", miseFile, err)
	}
	if found {
		return nil, nil
	}
	line := m.Key + " = " + m.Value
	var out []byte
	switch {
	case form == inlineSettings:
		open := at + bytes.IndexByte(doc[at:], '{') + 1
		rest := bytes.TrimLeft(doc[open:], " \t")
		switch rest[0] {
		case '}':
			line = " " + line + " "
		case '\n', '\r':
			line = " " + line + ","
		default:
			line = " " + line + ", "
		}
		start := bytes.LastIndexByte(doc[:at], '\n') + 1
		out = slices.Concat(doc[:start], []byte(m.Comment+"\n"), doc[start:open], []byte(line), rest)
	case at < 0:
		out = append(bytes.TrimRight(doc, "\n"), "\n\n[settings]\n"+m.Comment+"\n"+line+"\n"...)
	default:
		if form == dottedSettings {
			line = "settings." + line
		}
		out = slices.Concat(doc[:at], []byte("\n"+m.Comment+"\n"+line), doc[at:])
	}
	return []string{miseFile}, os.WriteFile(path, out, 0o644)
}

// settingsForm is how mise.toml writes its settings, where a new key has to follow it.
type settingsForm int

const (
	headerSettings settingsForm = iota
	dottedSettings
	inlineSettings
)

// place returns where the setting goes: the end of the line of the last settings key, or of the [settings] header
// when it has none; for an inline table the offset of its key; -1 when there are no settings. found says the key is there already.
func (m MiseSetting) place(doc []byte) (at int, found bool, form settingsForm, err error) {
	var p unstable.Parser
	p.Reset(doc)
	at = -1
	var table []string
	for p.NextExpression() {
		e := p.Expression()
		switch e.Kind {
		case unstable.Table, unstable.ArrayTable:
			table = keyPath(e)
			if slices.Equal(table, []string{"settings"}) {
				for it := e.Key(); it.Next(); {
					at = lineEnd(doc, int(it.Node().Raw.Offset+it.Node().Raw.Length))
				}
			}
		case unstable.KeyValue:
			key := slices.Concat(table, keyPath(e))
			if slices.Equal(key, []string{"settings", m.Key}) {
				return 0, true, form, nil
			}
			if slices.Equal(key, []string{"settings"}) && e.Value().Kind == unstable.InlineTable {
				for it := e.Value().Children(); it.Next(); {
					if slices.Equal(keyPath(it.Node()), []string{m.Key}) {
						return 0, true, form, nil
					}
				}
				for it := e.Key(); it.Next(); {
					at = int(it.Node().Raw.Offset + it.Node().Raw.Length)
				}
				form = inlineSettings
				continue
			}
			if len(key) > 1 && key[0] == "settings" && (len(table) == 0 || slices.Equal(table, []string{"settings"})) {
				at = lineEnd(doc, int(e.Raw.Offset+e.Raw.Length))
				if len(table) == 0 {
					form = dottedSettings
				}
			}
		}
	}
	return at, false, form, p.Error()
}

// lineEnd returns the offset of the newline that ends the line holding offset, or the end of doc.
func lineEnd(doc []byte, offset int) int {
	if i := bytes.IndexByte(doc[offset:], '\n'); i >= 0 {
		return offset + i
	}
	return len(doc)
}
