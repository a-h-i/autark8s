// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package syncplan_test

import (
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

func TestAPlanIsListedInTheOrderItRunsWithWhatEachStepWaitsFor(t *testing.T) {
	for name, tc := range map[string]struct {
		steps []syncplan.Step
		want  string
	}{
		"each after all before it": {[]syncplan.Step{
			{ID: "a", Title: "a long title that waits for nothing"},
			{ID: "b", Title: "Béta", Needs: []string{"a"}},
			{ID: "c", Title: "Gamma", Needs: []string{"a", "b"}, Lines: []string{"one", "two"}},
		}, " 1. a long title that waits for nothing\n 2. Béta     after 1\n 3. Gamma    after 2\n      one\n      two"},
		"some beside each other": {[]syncplan.Step{
			{ID: "d", Title: "last", Needs: []string{"a", "b", "c"}},
			{ID: "a", Title: "a"}, {ID: "b", Title: "b", Needs: []string{"a"}}, {ID: "c", Title: "c"},
		}, " 1. a\n 2. b       after 1\n 3. c\n 4. last    after 2, 3"},
		"a need that is not in the plan": {[]syncplan.Step{{ID: "a", Title: "a", Needs: []string{"x"}}}, " 1. a"},
		"nothing":                        {nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			plan, err := syncplan.New(tc.steps)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(plan.List(), "\n"); got != tc.want || plan.Len() != len(tc.steps) {
				t.Errorf("got\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}
