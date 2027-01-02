// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package syncplan

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/printable"
)

// List draws a plan whose steps still use Lines as a numbered list of its changes in the order they run, each with those it waits for. What is a title or a line
// of a step stays one line.
func (p Plan) List() []string {
	width := 0
	for _, s := range p.steps {
		if len(p.waitsFor(s)) > 0 {
			width = max(width, utf8.RuneCountInString(s.Title))
		}
	}
	var lines []string
	for i, s := range p.steps {
		line := fmt.Sprintf("%2d. %s", i+1, printable.Text(s.Title))
		if waits := p.waitsFor(s); len(waits) > 0 {
			line += strings.Repeat(" ", width-utf8.RuneCountInString(s.Title)+4) + "after " + joined(waits)
		}
		lines = append(lines, line)
		for _, part := range s.Lines {
			lines = append(lines, "      "+printable.Text(part))
		}
	}
	return lines
}

// Len is how many changes the plan has.
func (p Plan) Len() int { return len(p.steps) }

// Messages are those of every step, in the order of the plan.
func (p Plan) Messages() []Message { return slices.Clone(p.messages) }

// waitsFor are the numbers of the steps that s needs, in the order of the list.
func (p Plan) waitsFor(s Step) []int {
	var numbers []int
	for i, before := range p.steps {
		if slices.Contains(s.Needs, before.ID) {
			numbers = append(numbers, i+1)
		}
	}
	return numbers
}

func joined(numbers []int) string {
	var text []string
	for _, n := range numbers {
		text = append(text, strconv.Itoa(n))
	}
	return strings.Join(text, ", ")
}

// Steps gives the ordered changes for a visitor, or nil for a plan that uses List.
func (p Plan) Steps() []output.Step {
	if len(p.steps) == 0 || len(p.steps[0].Changes) == 0 {
		return nil
	}
	steps := make([]output.Step, len(p.steps))
	for i, s := range p.steps {
		steps[i] = output.Step{Name: s.Title, Number: i + 1, After: p.waitsFor(s), Changes: s.Changes}
	}
	return steps
}
