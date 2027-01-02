// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package syncplan

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTheEndSaysHowEachChangeEnded(t *testing.T) {
	titled := func(id string, needs ...string) Step { return Step{ID: id, Title: "Change " + id, Needs: needs} }
	cut := fmt.Errorf("the upgrade was cut off: %w", context.Canceled)
	for name, c := range map[string]struct {
		steps   []Step
		results Results
		want    []string
	}{
		"each way but a cancelled run": {
			[]Step{titled("a"), titled("b"), titled("c"), titled("d", "a", "b"), titled("e", "c", "d")},
			Results{{"a", Done, nil}, {"b", Failed, errors.New("main: refused\nbackup: no answer\n")}, {"c", Held, errors.New("the file is there")}, {"d", Held, nil}, {"e", Held, nil}},
			[]string{
				" 1. done     Change a",
				" 2. FAILED   Change b", "               main: refused", "               backup: no answer",
				" 3. held     Change c", "               the file is there",
				" 4. held     Change d, by 2",
				" 5. held     Change e, by 3, 4",
			},
		},
		"a cancelled run": {
			[]Step{titled("a"), titled("b", "a"), titled("c", "b")},
			Results{{"a", Done, nil}, {"b", Failed, cut}, {"c", NotStarted, context.Canceled}},
			[]string{" 1. done          Change a", " 2. FAILED        Change b", "                    the upgrade was cut off", " 3. not started   Change c"},
		},
		"text from outside": {
			[]Step{{ID: "a", Title: "Zone a\x1b[2J", Lines: []string{"a line of the list"}}},
			Results{{"a", Failed, errors.New("refused\x1b[2J")}},
			[]string{" 1. FAILED   Zone a?[2J", "               refused?[2J"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := planOf(t, c.steps).Ended(c.results); !slices.Equal(got, c.want) {
				t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(c.want, "\n"))
			}
		})
	}
}

func TestACommandIsNotCalledOnceItsStepIsCancelled(t *testing.T) {
	for name, guard := range map[string]error{"as the step starts": nil, "during a guard that passes": nil, "during a guard whose read fails": errBroken} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			n := &noted{}
			a := n.step("a")
			told := func(r Result) {
				if r.State == Running {
					cancel()
				}
			}
			if name != "as the step starts" {
				told = nil
				a.Guard = func(context.Context) error { cancel(); return guard }
			}
			got := planOf(t, []Step{a, n.step("b")}).Execute(ctx, told)
			if want := (Results{{"a", NotStarted, context.Canceled}, {"b", NotStarted, context.Canceled}}); !slices.Equal(got, want) {
				t.Errorf("ended %v, want %v", got, want)
			}
			if slices.Contains(n.calls, "run a") {
				t.Errorf("called %q", n.calls)
			}
		})
	}
}

// Ctrl-C reaches a tool at once, and the run a little later.
func TestNoStepStartsAfterOneThatCtrlCEnded(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	n := &noted{}
	a := n.step("a")
	a.Run = func(context.Context) error {
		time.AfterFunc(5*time.Millisecond, cancel)
		return errBroken
	}
	got := planOf(t, []Step{a, n.step("b"), n.step("c", "a")}).Execute(ctx, nil)
	if want := (Results{{"a", Failed, errBroken}, {"b", NotStarted, context.Canceled}, {"c", NotStarted, context.Canceled}}); !slices.Equal(got, want) {
		t.Errorf("ended %v, want %v", got, want)
	}
}
