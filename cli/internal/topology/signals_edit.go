// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// EditSignals returns raw, the content of a cluster's topology file, with the signals of remove taken out of its list and
// those of add put after the ones that stay. Every other line is as it was. It refuses a layout it can't edit that way.
func EditSignals(raw []byte, add, remove []string) ([]byte, error) {
	out := raw
	steps := make([]func(signalsText) ([]byte, error), 0, len(add)+len(remove))
	for _, s := range remove {
		steps = append(steps, func(t signalsText) ([]byte, error) { return t.without(s) })
	}
	for _, s := range add {
		steps = append(steps, func(t signalsText) ([]byte, error) { return t.with(s) })
	}
	want, err := readSignalsText(raw)
	if err != nil {
		return nil, err
	}
	expected := slices.DeleteFunc(want.names(), func(s string) bool { return slices.Contains(remove, s) })
	expected = append(expected, add...)
	for _, step := range steps {
		text, err := readSignalsText(out)
		if err != nil {
			return nil, errLayout
		}
		if out, err = step(text); err != nil {
			return nil, err
		}
	}
	if !onlySignalsDiffer(raw, out, expected) {
		return nil, errLayout
	}
	return out, nil
}

var errLayout = errors.New("can't change telemetry.signals in the way the file is laid out: write it as `telemetry: {signals: [metrics, logs]}`, or edit it by hand and run `autark8s cluster sync`")

// signalsText is a topology file with the place of its list of signals; list is nil when the file has none.
type signalsText struct {
	raw       []byte
	key, list *yaml.Node
}

func readSignalsText(raw []byte) (signalsText, error) {
	docs, err := yamledit.Decode(raw)
	if err != nil {
		return signalsText{}, err
	}
	if len(docs) != 1 || len(docs[0].Content) == 0 || docs[0].Content[0].Kind != yaml.MappingNode {
		return signalsText{}, errLayout
	}
	telemetry := yamledit.Get(docs[0].Content[0], "telemetry")
	if telemetry == nil {
		return signalsText{raw: raw}, nil
	}
	list := yamledit.Get(telemetry, "signals")
	if list == nil || list.Kind != yaml.SequenceNode {
		return signalsText{}, errLayout
	}
	return signalsText{raw, yamledit.Key(telemetry, "signals"), list}, nil
}

func (t signalsText) names() []string {
	var out []string
	if t.list != nil {
		for _, n := range t.list.Content {
			out = append(out, yamledit.Deref(n).Value)
		}
	}
	return out
}

// lineStart is the offset of the first byte of the line, counted from 1.
func (t signalsText) lineStart(line int) int {
	at := 0
	for ; line > 1; line-- {
		at += bytes.IndexByte(t.raw[at:], '\n') + 1
	}
	return at
}

// lineEnd is the offset after the line break of the line that holds at.
func (t signalsText) lineEnd(at int) int {
	if i := bytes.IndexByte(t.raw[at:], '\n'); i >= 0 {
		return at + i + 1
	}
	return len(t.raw)
}

// start is the offset of the node.
func (t signalsText) start(n *yaml.Node) int {
	at := t.lineStart(n.Line)
	for column := 1; column < n.Column; column++ {
		_, size := utf8.DecodeRune(t.raw[at:])
		at += size
	}
	return at
}

// end is the offset after a scalar written plain or in quotes.
func (t signalsText) end(n *yaml.Node) int {
	size := len(n.Value)
	if n.Style&(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle) != 0 {
		size += 2
	}
	return min(t.start(n)+size, len(t.raw))
}

// before is the text of the node's line up to the node.
func (t signalsText) before(n *yaml.Node) string {
	return string(t.raw[t.lineStart(n.Line):t.start(n)])
}

// splice is the file with the bytes from from to to replaced by text.
func (t signalsText) splice(from, to int, text string) []byte {
	return slices.Concat(t.raw[:from], []byte(text), t.raw[to:])
}

// newline is the line break the file uses.
func (t signalsText) newline() string {
	if bytes.Contains(t.raw, []byte("\r\n")) {
		return "\r\n"
	}
	return "\n"
}

// insertLine is the file with a line of its own at the offset, which starts a line or ends the file.
func (t signalsText) insertLine(at int, line string) []byte {
	if at > 0 && t.raw[at-1] != '\n' {
		return t.splice(at, at, t.newline()+line)
	}
	return t.splice(at, at, line+t.newline())
}

func (t signalsText) with(signal string) ([]byte, error) {
	if t.list == nil {
		return t.insertLine(len(t.raw), "telemetry:"+t.newline()+"  signals: ["+signal+"]"), nil
	}
	flow := t.list.Style&yaml.FlowStyle != 0
	if len(t.list.Content) == 0 {
		at := t.start(t.list) + 1
		return t.splice(at, at, signal), nil
	}
	last := t.list.Content[len(t.list.Content)-1]
	at, prefix := t.end(last), t.before(last)
	if !flow {
		if !isDash(prefix) {
			return nil, errLayout
		}
		return t.insertLine(t.lineEnd(at), prefix+signal), nil
	}
	rest := string(t.raw[at:t.lineEnd(at)])
	if closes(rest) || strings.TrimSpace(prefix) != "" {
		return t.splice(at, at, ", "+signal), nil
	}
	if strings.HasPrefix(strings.TrimSpace(rest), ",") {
		return t.insertLine(t.lineEnd(at), prefix+signal+","), nil
	}
	added := t
	added.raw = t.splice(at, at, ",")
	return added.insertLine(added.lineEnd(at), prefix+signal), nil
}

func (t signalsText) without(signal string) ([]byte, error) {
	i := slices.Index(t.names(), signal)
	if i < 0 {
		return t.raw, nil
	}
	n := t.list.Content[i]
	at, end, prefix := t.start(n), t.end(n), t.before(n)
	if t.list.Style&yaml.FlowStyle == 0 {
		return t.withoutLine(n)
	}
	rest := strings.TrimSpace(string(t.raw[end:t.lineEnd(end)]))
	rest, comma := strings.CutPrefix(rest, ",")
	rest = strings.TrimSpace(rest)
	switch {
	case strings.TrimSpace(prefix) == "" && (rest == "" || rest[0] == '#'):
		return t.splice(t.lineStart(n.Line), t.lineEnd(end), ""), nil
	case i > 0 && t.list.Content[i-1].Line == n.Line:
		return t.splice(t.end(t.list.Content[i-1]), end, ""), nil
	case comma:
		end += bytes.IndexByte(t.raw[end:], ',') + 1
		for end < len(t.raw) && t.raw[end] == ' ' {
			end++
		}
	}
	return t.splice(at, end, ""), nil
}

// withoutLine takes the line of an entry out of a list with one to a line; the last one leaves `[]` beside the key.
func (t signalsText) withoutLine(n *yaml.Node) ([]byte, error) {
	if !isDash(t.before(n)) {
		return nil, errLayout
	}
	out := t.splice(t.lineStart(n.Line), t.lineEnd(t.end(n)), "")
	if len(t.list.Content) > 1 {
		return out, nil
	}
	at := t.end(t.key)
	if at >= len(t.raw) || t.raw[at] != ':' {
		return nil, errLayout
	}
	return slices.Concat(out[:at+1], []byte(" []"), out[at+1:]), nil
}

// isDash says whether the text before an entry is that of a list with one to a line.
func isDash(before string) bool { return strings.TrimSpace(before) == "-" }

// closes says whether the rest of an entry's line closes its list, before any comment.
func closes(rest string) bool {
	code, _, _ := strings.Cut(rest, "#")
	return strings.Contains(code, "]")
}

// onlySignalsDiffer says whether after states the signals, and all that before states beside them.
func onlySignalsDiffer(before, after []byte, signals []string) bool {
	text, err := readSignalsText(after)
	if err != nil || text.list == nil && len(signals) > 0 || !slices.Equal(text.names(), signals) {
		return false
	}
	var was, is map[string]any
	if yaml.Unmarshal(before, &was) != nil || yaml.Unmarshal(after, &is) != nil {
		return false
	}
	delete(was, "telemetry")
	delete(is, "telemetry")
	return reflect.DeepEqual(was, is)
}

// CheckSignals refuses a name that is no signal.
func CheckSignals(names []string) error {
	for _, n := range names {
		if !slices.Contains(signals, n) {
			return fmt.Errorf("%q is no signal; the signals are %s", n, strings.Join(signals, ", "))
		}
	}
	return nil
}
