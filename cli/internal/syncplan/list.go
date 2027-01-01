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
)

// List draws the plan as a numbered list of its steps in the order they run, each with the steps it waits for.
func (p Plan) List() []string {
	width := 0
	for _, s := range p.steps {
		if len(p.waitsFor(s)) > 0 {
			width = max(width, utf8.RuneCountInString(s.Title))
		}
	}
	var lines []string
	for i, s := range p.steps {
		line := fmt.Sprintf("%2d. %s", i+1, s.Title)
		if waits := p.waitsFor(s); len(waits) > 0 {
			line += strings.Repeat(" ", width-utf8.RuneCountInString(s.Title)+4) + "after " + strings.Join(waits, ", ")
		}
		lines = append(lines, line)
		for _, part := range s.Lines {
			lines = append(lines, "      "+part)
		}
	}
	return lines
}

// Len is how many steps the plan has.
func (p Plan) Len() int { return len(p.steps) }

// waitsFor are the numbers of the steps that s waits for, without those that another of them waits for already.
func (p Plan) waitsFor(s Step) []string {
	var numbers []string
	for i, before := range p.steps {
		if slices.Contains(s.Needs, before.ID) && !slices.ContainsFunc(p.steps, func(between Step) bool {
			return slices.Contains(s.Needs, between.ID) && p.needs(between, before.ID)
		}) {
			numbers = append(numbers, strconv.Itoa(i+1))
		}
	}
	return numbers
}

// needs says whether s waits for the step with the ID, itself or through another.
func (p Plan) needs(s Step, id string) bool {
	return slices.Contains(s.Needs, id) || slices.ContainsFunc(p.steps, func(other Step) bool {
		return slices.Contains(s.Needs, other.ID) && p.needs(other, id)
	})
}
