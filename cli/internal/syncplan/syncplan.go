// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package syncplan holds a plan of steps and runs it. It knows nothing of clusters.
package syncplan

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// Step is one change: a command and the queries around it. A part that is nil does nothing.
type Step struct {
	ID string
	// Title says what the step does, in one line, and Lines name the parts of it that have a line of their own.
	Title string
	Lines []string
	// Needs are the IDs of the steps that have to be done before this one starts. One that is not in the plan is met.
	Needs []string
	// Preview runs before the question.
	Preview func(context.Context) error
	// Guard runs just before the command; its error holds the step.
	Guard func(context.Context) error
	// Run is the command.
	Run func(context.Context) error
	// Verify runs after a command that ended well; its error fails the step.
	Verify func(context.Context) error
}

// Middleware is a decorator around each step of a plan. It gets every part of the step, none of them nil.
type Middleware func(Step) Step

// Plan is steps in the order they run. It can't be changed.
type Plan struct {
	steps []Step
}

// New orders the steps by their needs, else as given, each in its middleware; it refuses an ID used twice and a circle of needs.
func New(steps []Step, around ...Middleware) (Plan, error) {
	ids := map[string]bool{}
	for _, s := range steps {
		if ids[s.ID] {
			return Plan{}, fmt.Errorf("the plan has two steps %s", s.ID)
		}
		ids[s.ID] = true
	}
	var p Plan
	placed := map[string]bool{}
	left := slices.Clone(steps)
	for len(left) > 0 {
		next := slices.IndexFunc(left, func(s Step) bool {
			return !slices.ContainsFunc(s.Needs, func(id string) bool { return ids[id] && !placed[id] })
		})
		if next < 0 {
			return Plan{}, fmt.Errorf("no step of %s can start: each waits for another", strings.Join(idsOf(left), ", "))
		}
		placed[left[next].ID] = true
		p.steps = append(p.steps, dressed(left[next], around))
		left = slices.Delete(left, next, next+1)
	}
	return p, nil
}

func dressed(s Step, around []Middleware) Step {
	s.Needs = slices.Clone(s.Needs)
	for _, part := range []*func(context.Context) error{&s.Preview, &s.Guard, &s.Run, &s.Verify} {
		if *part == nil {
			*part = func(context.Context) error { return nil }
		}
	}
	for _, m := range around {
		s = m(s)
	}
	return s
}

func idsOf(steps []Step) []string {
	var ids []string
	for _, s := range steps {
		ids = append(ids, s.ID)
	}
	return ids
}

// State is how a step ended.
type State string

const (
	// Running is a step that was started and has not ended; no result has it.
	Running State = "running"
	Done    State = "done"
	Failed  State = "failed"
	// Held is a step whose command was not started.
	Held State = "held"
)

// Result is how the step with the ID ended, and why where it is not Done. A step that is held for one before it has no error.
type Result struct {
	ID    string
	State State
	Err   error
}

// Results are those of every step, in the order of the plan.
type Results []Result

// Done says whether the step with the ID is in the plan and done.
func (r Results) Done(id string) bool {
	return slices.ContainsFunc(r, func(one Result) bool { return one.ID == id && one.State == Done })
}

// Err is the first error, or nil where every step is done.
func (r Results) Err() error {
	for _, one := range r {
		if one.Err != nil {
			return one.Err
		}
	}
	return nil
}

// Preview asks the steps' previews, and ends at the first that fails.
func (p Plan) Preview(ctx context.Context) error {
	for _, s := range p.steps {
		if err := s.Preview(ctx); err != nil {
			return err
		}
	}
	return nil
}

// Execute runs the steps one at a time. It holds each that needs one that is not done, and starts none once ctx is cancelled.
// told, when not nil, gets each step as it starts, Running, and as it ends.
func (p Plan) Execute(ctx context.Context, told func(Result)) Results {
	if told == nil {
		told = func(Result) {}
	}
	var results Results
	// undone are the steps of the plan that did not end well.
	undone := map[string]bool{}
	for _, s := range p.steps {
		result := Result{ID: s.ID, State: Held}
		if !slices.ContainsFunc(s.Needs, func(id string) bool { return undone[id] }) {
			told(Result{ID: s.ID, State: Running})
			result = s.execute(ctx)
		}
		undone[s.ID] = result.State != Done
		results = append(results, result)
		told(result)
	}
	return results
}

func (s Step) execute(ctx context.Context) Result {
	if err := ctx.Err(); err != nil {
		return Result{s.ID, Held, err}
	}
	if err := s.Guard(ctx); err != nil {
		return Result{s.ID, Held, err}
	}
	err := s.Run(ctx)
	if err == nil {
		err = s.Verify(ctx)
	}
	if err != nil {
		return Result{s.ID, Failed, err}
	}
	return Result{ID: s.ID, State: Done}
}
