// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package syncplan

import (
	"context"
	"errors"
	"slices"
	"testing"
)

var errBroken = errors.New("broken")

// recording is a plan of the steps a and b that notes each call in order, and fails the one named fails.
func recording(fails string) (Plan, *[]string) {
	var calls []string
	call := func(name string) func(context.Context) error {
		return func(context.Context) error {
			calls = append(calls, name)
			if name == fails {
				return errBroken
			}
			return nil
		}
	}
	step := func(id string) Step {
		return Step{ID: id, Preview: call("preview " + id), Run: call("run " + id), Verify: call("verify " + id)}
	}
	return New(step("a"), step("b")), &calls
}

func TestAStepIsDoneOnlyOnceItsCommandEndedWellAndIsVerified(t *testing.T) {
	for name, c := range map[string]struct {
		fails string
		calls []string
		want  []Result
	}{
		"nothing fails":                {"", []string{"run a", "verify a", "run b", "verify b"}, []Result{{"a", Done, nil}, {"b", Done, nil}}},
		"a command that fails":         {"run a", []string{"run a"}, []Result{{"a", Failed, errBroken}}},
		"a command that did not do it": {"verify a", []string{"run a", "verify a"}, []Result{{"a", Failed, errBroken}}},
		"a later step that fails":      {"run b", []string{"run a", "verify a", "run b"}, []Result{{"a", Done, nil}, {"b", Failed, errBroken}}},
	} {
		t.Run(name, func(t *testing.T) {
			plan, calls := recording(c.fails)
			if got := plan.Execute(t.Context()); !slices.Equal(got, c.want) {
				t.Errorf("ended %v, want %v", got, c.want)
			}
			if !slices.Equal(*calls, c.calls) {
				t.Errorf("called %q, want %q", *calls, c.calls)
			}
		})
	}
}

func TestAPreviewThatFailsEndsThePreviewsAndRunsNothing(t *testing.T) {
	plan, calls := recording("preview a")
	if err := plan.Preview(t.Context()); err != errBroken {
		t.Errorf("got %v", err)
	}
	if want := []string{"preview a"}; !slices.Equal(*calls, want) {
		t.Errorf("called %q, want %q", *calls, want)
	}
}
