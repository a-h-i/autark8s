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
)

// MiseSetting writes Key = Value, with the Comment line above it, at the end of mise.toml's [settings], or in a
// new [settings] at the end of the file. A project whose mise.toml has the key keeps it as it is.
type MiseSetting struct {
	// Key is the setting's name, Value its TOML text and Comment its comment line, with the #.
	Key, Value, Comment string
}

// Apply writes the setting where it is missing and returns mise.toml, or nothing when the file has it.
func (m MiseSetting) Apply(env Env) ([]string, error) {
	path := filepath.Join(env.Root, miseFile)
	doc, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	at, found, err := m.place(doc)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", miseFile, err)
	}
	if found {
		return nil, nil
	}
	lines := m.Comment + "\n" + m.Key + " = " + m.Value
	var out []byte
	if at < 0 {
		out = append(bytes.TrimRight(doc, "\n"), "\n\n[settings]\n"+lines+"\n"...)
	} else {
		out = slices.Concat(doc[:at], []byte("\n"+lines), doc[at:])
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, out, info.Mode().Perm()); err != nil {
		return nil, err
	}
	return []string{miseFile}, nil
}

// place returns where the setting goes: the end of the line of [settings]'s last key, or of its header when it
// has none; -1 when the file has no [settings]. found says the key is there already.
func (m MiseSetting) place(doc []byte) (at int, found bool, err error) {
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
				return 0, true, nil
			}
			if len(key) > 1 && key[0] == "settings" && slices.Equal(table, []string{"settings"}) {
				at = lineEnd(doc, int(e.Raw.Offset+e.Raw.Length))
			}
		}
	}
	return at, false, p.Error()
}

// lineEnd returns the offset of the newline that ends the line holding offset, or the end of doc.
func lineEnd(doc []byte, offset int) int {
	if i := bytes.IndexByte(doc[offset:], '\n'); i >= 0 {
		return offset + i
	}
	return len(doc)
}
