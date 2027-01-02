// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package syncplan

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// Ended draws how each change of the plan ended, by its number in the list: why one failed or was refused, and what held one.
func (p Plan) Ended(results Results) []string {
	word := func(s State) string {
		if s == Failed {
			return "FAILED"
		}
		return string(s)
	}
	width := len(word(Failed))
	for _, r := range results {
		width = max(width, len(word(r.State)))
	}
	var lines []string
	for i, r := range results {
		line := fmt.Sprintf("%2d. %-*s   %s", i+1, width, word(r.State), printable.Text(p.steps[i].Title))
		if r.State == Held {
			line += by(p.steps[i].heldBy(results))
		}
		lines = append(lines, line)
		if r.Err == nil || r.State == NotStarted {
			continue
		}
		for _, reason := range strings.Split(strings.TrimSpace(tool.Uncancelled(r.Err.Error())), "\n") {
			lines = append(lines, strings.Repeat(" ", width+9)+printable.Text(reason))
		}
	}
	return lines
}

// by names the steps at the places by their numbers in the list.
func by(places []int) string {
	if len(places) == 0 {
		return ""
	}
	var numbers []string
	for _, place := range places {
		numbers = append(numbers, strconv.Itoa(place+1))
	}
	return ", by " + strings.Join(numbers, ", ")
}
