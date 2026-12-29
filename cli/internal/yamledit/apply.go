// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package yamledit

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// Entry is a key to put into a map, with its value.
type Entry struct {
	Key   string
	Value any
}

// Change says which entries of the map at a path of keys go, or are put there.
type Change struct {
	path []string
	keys []string
	puts []Entry
}

// Remove takes the entries with these keys out of the map at path.
func Remove(path []string, keys ...string) Change { return Change{path: path, keys: keys} }

// Put puts the entries, none of which the map at path may hold, after its others.
func Put(path []string, entries ...Entry) Change { return Change{path: path, puts: entries} }

var byteOrderMark = []byte("\ufeff")

// Apply makes the change by position in the text of a file of one document, and leaves every other byte.
// It returns the new text, or an error and no text when the layout can't be kept.
func Apply(text []byte, change Change) ([]byte, error) {
	if err := change.CheckText(text); err != nil {
		return nil, err
	}
	body := bytes.TrimPrefix(text, byteOrderMark)
	d, err := read(body)
	if err != nil {
		return nil, err
	}
	if d.second != 0 {
		return nil, change.refuse(d.second, "there is a second document")
	}
	m, braced, parent, err := d.find(change.path)
	if err != nil {
		return nil, err
	}
	removed := map[*yaml.Node]bool{}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if slices.Contains(change.keys, m.Content[i].Value) {
			removed[m.Content[i]] = true
		}
	}
	for _, e := range change.puts {
		if Get(m, e.Key) != nil {
			return nil, fmt.Errorf("%s is there already", e.Key)
		}
	}
	if key, name := twice(d.root, m, removed); key != nil {
		return nil, change.refuse(key.Line, "the key "+name+" is there twice")
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if key := m.Content[i]; removed[key] && d.explicit(key) {
			return nil, change.refuse(key.Line, "the entry has an explicit mapping key, `?`")
		}
	}
	var edits []splice
	switch {
	case len(removed) > 0 && braced:
		edits = d.removeInBraces(m, removed)
	case len(removed) > 0:
		edits = d.removeLines(m, removed)
	case len(change.puts) > 0:
		items, err := render(change.puts)
		if err != nil {
			return nil, err
		}
		edits = d.put(m, braced, parent, items)
	}
	if len(edits) == 0 {
		return text, nil
	}
	out := spliced(body, edits)
	if bytes.HasPrefix(text, byteOrderMark) {
		out = append(slices.Clone(byteOrderMark), out...)
	}
	if !means(text, out, change) || !touchedOnly(body, bytes.TrimPrefix(out, byteOrderMark), edits, d.toKeep(m, removed)) {
		return nil, change.refuse(m.Line, "the edit would change more than was asked")
	}
	return out, nil
}

// CheckText refuses a text whose lines can't be told apart by their bytes: not UTF-8, or line ends other than all LF or all CRLF.
func (c Change) CheckText(text []byte) error {
	line := 1
	crlf := false
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRune(text[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			return c.refuse(line, "the text is not UTF-8")
		case r == '\r' && (i+1 == len(text) || text[i+1] != '\n'):
			return c.refuse(line, "a carriage return stands alone")
		case r == '\u0085' || r == '\u2028' || r == '\u2029':
			return c.refuse(line, "a Unicode line break is used")
		case r == '\n':
			ends := i > 0 && text[i-1] == '\r'
			if line > 1 && ends != crlf {
				return c.refuse(line, "the line ends are mixed")
			}
			crlf = ends
			line++
		}
		i += size
	}
	return nil
}

// refuse is the error for a layout the change can't keep, with what to do by hand.
func (c Change) refuse(line int, reason string) error {
	where := strings.Join(c.path, ".")
	hand := "take " + strings.Join(c.keys, ", ") + " out of " + where + " by hand"
	if len(c.puts) > 0 {
		items, err := render(c.puts)
		if err != nil {
			return err
		}
		hand = "add `" + strings.Join(items, "`, `") + "` under " + where + " by hand"
	}
	return fmt.Errorf("line %d: %s; %s", line, reason, hand)
}

// render writes each entry as one line in flow style.
func render(entries []Entry) ([]string, error) {
	var items []string
	for _, e := range entries {
		key, err := flow(e.Key)
		if err != nil {
			return nil, err
		}
		value, err := flow(e.Value)
		if err != nil {
			return nil, err
		}
		items = append(items, key+": "+value)
	}
	return items, nil
}

// flow writes a value on one line, with the spaces inside braces that the starters have.
func flow(value any) (string, error) {
	var parts []string
	switch v := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			item, err := render([]Entry{{Key: k, Value: v[k]}})
			if err != nil {
				return "", err
			}
			parts = append(parts, item...)
		}
		if len(parts) == 0 {
			return "{}", nil
		}
		return "{ " + strings.Join(parts, ", ") + " }", nil
	case []any:
		for _, element := range v {
			part, err := flow(element)
			if err != nil {
				return "", err
			}
			parts = append(parts, part)
		}
		return "[" + strings.Join(parts, ", ") + "]", nil
	}
	out, err := yaml.Marshal(value)
	return strings.TrimSuffix(string(out), "\n"), err
}
