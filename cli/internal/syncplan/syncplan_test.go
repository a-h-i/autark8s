// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package syncplan

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

var errBroken = errors.New("broken")

// noted makes steps that note each call in order, and fail the one named fails.
type noted struct {
	calls []string
	fails string
}

func (n *noted) call(name string) func(context.Context) error {
	return func(context.Context) error {
		n.calls = append(n.calls, name)
		if name == n.fails {
			return errBroken
		}
		return nil
	}
}

func (n *noted) step(id string, needs ...string) Step {
	return Step{ID: id, Needs: needs, Preview: n.call("preview " + id), Guard: n.call("guard " + id), Run: n.call("run " + id), Verify: n.call("verify " + id)}
}

func planOf(t *testing.T, steps []Step, around ...Middleware) Plan {
	t.Helper()
	plan, err := New(steps, around...)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestAStepIsDoneOnlyOnceItsCommandEndedWellAndIsVerified(t *testing.T) {
	a, b := []string{"guard a", "run a", "verify a"}, []string{"guard b", "run b", "verify b"}
	for name, c := range map[string]struct {
		fails string
		calls []string
		want  Results
	}{
		"nothing fails":                {"", slices.Concat(a, b), Results{{"a", Done, nil}, {"b", Done, nil}}},
		"a guard that refuses":         {"guard a", a[:1], Results{{"a", Held, errBroken}, {"b", Held, nil}}},
		"a command that fails":         {"run a", a[:2], Results{{"a", Failed, errBroken}, {"b", Held, nil}}},
		"a command that did not do it": {"verify a", a, Results{{"a", Failed, errBroken}, {"b", Held, nil}}},
		"a later step that fails":      {"run b", slices.Concat(a, b[:2]), Results{{"a", Done, nil}, {"b", Failed, errBroken}}},
	} {
		t.Run(name, func(t *testing.T) {
			n := &noted{fails: c.fails}
			got := planOf(t, []Step{n.step("a"), n.step("b", "a")}).Execute(t.Context(), nil)
			if !slices.Equal(got, c.want) {
				t.Errorf("ended %v, want %v", got, c.want)
			}
			if !slices.Equal(n.calls, c.calls) {
				t.Errorf("called %q, want %q", n.calls, c.calls)
			}
			failed := c.fails != ""
			if err := got.Err(); (err == errBroken) != failed || got.Done("a") != (c.want[0].State == Done) || got.Done("other") {
				t.Errorf("error %v, a done %t, a step that is not there done %t", err, got.Done("a"), got.Done("other"))
			}
		})
	}
}

func TestStepsRunInTheOrderGivenWhereTheirNeedsAllowIt(t *testing.T) {
	n := &noted{}
	steps := []Step{{ID: "c", Needs: []string{"b"}}, {ID: "a", Needs: []string{"not in the plan"}}, {ID: "b"}, {ID: "d"}}
	for i := range steps {
		steps[i].Run = n.call(steps[i].ID)
	}
	if err := planOf(t, steps).Execute(t.Context(), nil).Err(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"a", "b", "c", "d"}; !slices.Equal(n.calls, want) {
		t.Errorf("ran %q, want %q", n.calls, want)
	}
}

func TestAPlanThatCannotBeOrderedIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		steps []Step
		want  string
	}{
		"a circle":          {[]Step{{ID: "a"}, {ID: "b", Needs: []string{"a", "c"}}, {ID: "c", Needs: []string{"b"}}}, "no step of b, c can start: each waits for another"},
		"a need of its own": {[]Step{{ID: "a", Needs: []string{"a"}}}, "no step of a can start: each waits for another"},
		"two steps, one ID": {[]Step{{ID: "a"}, {ID: "a"}}, "the plan has two steps a"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := New(c.steps); err == nil || err.Error() != c.want {
				t.Errorf("got %v, want %s", err, c.want)
			}
		})
	}
}

func TestEveryPreviewIsAskedUntilOneFails(t *testing.T) {
	for fails, want := range map[string][]string{
		"":          {"preview a", "preview b"},
		"preview a": {"preview a"},
	} {
		n := &noted{fails: fails}
		err := planOf(t, []Step{n.step("a"), n.step("b", "a")}).Preview(t.Context())
		if (err == errBroken) != (fails != "") || !slices.Equal(n.calls, want) {
			t.Errorf("failing %q: got %v, called %q, want %q", fails, err, n.calls, want)
		}
	}
}

func TestNoStepStartsOnceTheRunIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	n := &noted{}
	a := n.step("a")
	a.Verify = func(context.Context) error { cancel(); return nil }
	got := planOf(t, []Step{a, n.step("b", "a")}).Execute(ctx, nil)
	if want := (Results{{"a", Done, nil}, {"b", Held, context.Canceled}}); !slices.Equal(got, want) {
		t.Errorf("ended %v, want %v", got, want)
	}
	if strings.Contains(strings.Join(n.calls, " "), " b") {
		t.Errorf("called %q", n.calls)
	}
}

func TestMiddlewareGoesAroundEveryPartOfEveryStep(t *testing.T) {
	n := &noted{}
	around := func(s Step) Step {
		for _, part := range []*func(context.Context) error{&s.Preview, &s.Guard, &s.Run, &s.Verify} {
			inner := *part
			*part = func(ctx context.Context) error {
				n.calls = append(n.calls, "around "+s.ID)
				return inner(ctx)
			}
		}
		return s
	}
	plan := planOf(t, []Step{{ID: "a"}, {ID: "b", Run: n.call("run b")}}, around)
	if err := errors.Join(plan.Preview(t.Context()), plan.Execute(t.Context(), nil).Err()); err != nil {
		t.Fatal(err)
	}
	want := []string{"around a", "around b", "around a", "around a", "around a", "around b", "around b", "run b", "around b"}
	if !slices.Equal(n.calls, want) {
		t.Errorf("called %q, want %q", n.calls, want)
	}
}

func TestEachStepIsToldAsItStartsAndAsItEnds(t *testing.T) {
	n := &noted{fails: "run b"}
	var told []Result
	planOf(t, []Step{n.step("a"), n.step("b", "a"), n.step("c", "b")}).Execute(t.Context(), func(r Result) { told = append(told, r) })
	want := []Result{{"a", Running, nil}, {"a", Done, nil}, {"b", Running, nil}, {"b", Failed, errBroken}, {"c", Held, nil}}
	if !slices.Equal(told, want) {
		t.Errorf("got %v, want %v", told, want)
	}
}
