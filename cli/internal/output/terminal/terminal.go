// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package terminal shows output parts on the two streams of a command.
package terminal

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode/utf8"

	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/printable"
)

// View remembers the first write failure on each stream independently.
type View struct {
	out, diagnostics stream
}

type stream struct {
	writer io.Writer
	err    error
}

func (s *stream) Write(p []byte) (int, error) {
	if s.err != nil {
		return 0, s.err
	}
	n, err := s.writer.Write(p)
	s.err = err
	return n, err
}

func New(out, diagnostics io.Writer) *View {
	return &View{out: stream{writer: out}, diagnostics: stream{writer: diagnostics}}
}

func (v *View) Err() error { return errors.Join(v.out.err, v.diagnostics.err) }

func (v *View) Message(m output.Message) {
	w := &v.out
	if m.Stderr {
		w = &v.diagnostics
	}
	if m.Warning {
		m.Text = "warning: " + m.Text
	}
	fmt.Fprintf(w, "%s\n", printable.Text(m.Text))
}

func (v *View) Question(q output.Question) {
	fmt.Fprintf(&v.diagnostics, "%s [y/N] ", printable.Text(q.Text))
}

var verbs = map[output.Action]struct{ plan, done string }{
	output.Add:     {"add", "created"},
	output.Update:  {"update", "changed"},
	output.Replace: {"replace", "replaced"},
	output.Remove:  {"remove", "removed"},
	output.Restart: {"RESTART", "restarted"},
}

func (v *View) Result(r output.Result) {
	fmt.Fprintf(&v.out, "%s %s\n", verbs[r.Action].done, printable.Text(named(r.Kind, r.Name)))
}

func (v *View) Next(next output.Next) {
	if len(next) == 1 {
		fmt.Fprintf(&v.out, "next: %s\n", instruction(next[0]))
		v.toCopy(next[0])
		return
	}
	for i, step := range next {
		if i == 0 {
			fmt.Fprintln(&v.out, "next:")
		}
		fmt.Fprintf(&v.out, "%2d. %s\n", i+1, instruction(step))
		v.toCopy(step)
	}
}

// toCopy gives the value a line of its own, so that nothing else is copied with it.
func (v *View) toCopy(step output.Instruction) {
	if step.Copy != "" {
		fmt.Fprintf(&v.out, "    %s\n", printable.Text(step.Copy))
	}
}

func instruction(step output.Instruction) string {
	var texts []string
	for _, text := range []string{step.Condition, step.Action} {
		if text != "" {
			texts = append(texts, text)
		}
	}
	if step.Command != "" {
		texts = append(texts, "`"+step.Command+"`")
	}
	return printable.Text(strings.Join(texts, ": "))
}

func (v *View) Table(table output.Table) {
	if v.out.err != nil {
		return
	}
	t := tabwriter.NewWriter(&v.out, 0, 0, 2, ' ', 0)
	for _, row := range append([][]string{table.Header}, table.Rows...) {
		cells := make([]string, len(row))
		for i, cell := range row {
			cells[i] = "-"
			if cell != "" {
				cells[i] = printable.Text(cell)
			}
		}
		fmt.Fprintln(t, strings.Join(cells, "\t"))
	}
	_ = t.Flush()
}

func (v *View) step(s output.Step, width int) {
	var after []string
	for _, n := range s.After {
		after = append(after, strconv.Itoa(n))
	}
	title := printable.Text(s.Name)
	if len(after) > 0 {
		title += strings.Repeat(" ", width-utf8.RuneCountInString(title)+4) + "after " + strings.Join(after, ", ")
	}
	fmt.Fprintf(&v.out, "%2d. %s\n", s.Number, title)
	for changes := s.Changes; len(changes) > 0; {
		c := changes[0]
		names := []string{c.Name}
		changes = changes[1:]
		for len(changes) > 0 && together(c, changes[0]) {
			names = append(names, changes[0].Name)
			changes = changes[1:]
		}
		v.change(c, named(c.Kind, printable.Enumerate(names)))
	}
}

func together(a, b output.Change) bool {
	return a.Kind != output.Setting && a.Kind != output.List && !a.Loses && !b.Loses && a.Action == b.Action && a.Kind == b.Kind && slices.Equal(a.Fields, b.Fields)
}

func named(kind, name string) string {
	switch kind {
	case output.File, output.Folder, output.Setting, output.List, "":
		return name
	default:
		return kind + " " + name
	}
}

func (v *View) detail(text string) { fmt.Fprintf(&v.out, "      %s\n", printable.Text(text)) }

func (v *View) change(c output.Change, name string) {
	verb := verbs[c.Action].plan
	if (c.Kind == output.File || c.Kind == output.Folder) && c.Action == output.Add {
		verb = "create"
	}
	if c.Loses {
		verb = "LOSES DATA: " + verb
	}
	if c.Kind == output.List {
		v.list(name, c.Fields)
		return
	}
	if c.Kind == output.Setting {
		if c.Action != output.Update || c.Loses || len(c.Fields) == 0 {
			v.detail(verb + " " + name)
		}
		for _, field := range c.Fields {
			v.detail(setting(name+"."+field.Name, field))
		}
		return
	}
	var fields []string
	for _, f := range c.Fields {
		text := f.Name + " " + value(f.Is)
		if f.Was.Kind() != output.Absent {
			text = f.Name + " " + value(f.Was) + " -> " + value(f.Is)
		}
		fields = append(fields, text)
	}
	if len(fields) > 0 {
		name += " (" + strings.Join(fields, ", ") + ")"
	}
	v.detail(verb + " " + name)
}

func (v *View) list(name string, fields []output.Field) {
	var added, removed []string
	for _, field := range fields {
		if field.Is.Kind() == output.Absent {
			removed = append(removed, value(field.Was))
		} else {
			added = append(added, value(field.Is))
		}
	}
	if len(added) > 0 {
		v.detail("add " + printable.Enumerate(added) + " to " + name)
	}
	if len(removed) > 0 {
		v.detail("remove " + printable.Enumerate(removed) + " from " + name)
	}
}

func setting(name string, field output.Field) string {
	switch {
	case field.Is.Kind() == output.Absent:
		return "remove " + name + ", which was " + value(field.Was)
	case field.Was.Kind() == output.Absent:
		return "set " + name + " to " + value(field.Is)
	default:
		return "set " + name + " to " + value(field.Is) + ", in place of " + value(field.Was)
	}
}

func value(x output.Value) string {
	switch x.Kind() {
	case output.Absent:
		return "(absent)"
	case output.SecretValue:
		return "(secret)"
	case output.UnknownValue:
		return "(not known yet)"
	default:
		return printable.Name(x.Text())
	}
}

func (v *View) Plan(plan output.Plan) {
	v.heading(plan.Subject, len(plan.Steps))
	width := 0
	for _, s := range plan.Steps {
		if len(s.After) > 0 {
			width = max(width, utf8.RuneCountInString(printable.Text(s.Name)))
		}
	}
	for _, s := range plan.Steps {
		v.step(s, width)
	}
	v.endList(len(plan.Steps))
}

func (v *View) heading(subject string, count int) {
	noun := "change"
	if count != 1 {
		noun = "changes"
	}
	fmt.Fprintf(&v.out, "\n%s: %d %s\n\n", printable.Text(subject), count, noun)
}

// LegacyList shows a plan whose steps still use lines.
func (v *View) LegacyList(subject string, count int, lines []string) {
	v.heading(subject, count)
	fmt.Fprintf(&v.out, "%s\n", strings.Join(lines, "\n"))
	v.endList(count)
}

func (v *View) endList(count int) {
	fmt.Fprintf(&v.out, "\n")
	if count > 1 {
		fmt.Fprintf(&v.out, "What needs a step that fails is held, and the rest goes on.\n\n")
	}
}
