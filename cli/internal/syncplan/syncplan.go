// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package syncplan holds a plan of steps and runs it. It knows nothing of clusters.
package syncplan

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// Step is one change: a command and the queries around it. A part that is nil does nothing. One with Messages and no Run is no change:
// its messages are shown, and nothing else of it is used.
type Step struct {
	// ID names the step in its part. The only step of a part needs none.
	ID string
	// Title names the step. Lines describe steps without structured Changes.
	Title   string
	Lines   []string
	Changes []output.Change
	// Messages are what is known of the step before the question.
	Messages []Message
	// Needs are the IDs of the steps of the same part that have to be done before this one starts.
	Needs []string
	// follows are the IDs of the steps in the plan that only have to have ended.
	follows []string
	// Preview runs before the question.
	Preview func(context.Context) error
	// Guard runs just before the command; its error holds the step.
	Guard func(context.Context) error
	// Run is the command.
	Run func(context.Context) error
	// Verify runs after a command that ended well; its error fails the step.
	Verify func(context.Context) error
}

// tells says whether the step has messages and nothing to run.
func (s Step) tells() bool { return s.Run == nil && len(s.Messages) > 0 }

// Middleware is a decorator around each change of a plan. It gets every part of the step, none of them nil.
type Middleware func(Step) Step

// Plan is steps in the order they run. It can't be changed.
type Plan struct {
	steps    []Step
	messages []Message
}

// New is the plan of the whole, its steps in the order of its parts wherever their needs allow it, each in its middleware. It refuses a
// circle, a step ID used twice, and a name that no part or step has.
func New(whole Part, around ...Middleware) (Plan, error) {
	left, err := whole.steps()
	if err != nil {
		return Plan{}, err
	}
	var p Plan
	placed := map[string]bool{}
	for len(left) > 0 {
		next := slices.IndexFunc(left, func(s Step) bool {
			return !slices.ContainsFunc(slices.Concat(s.Needs, s.follows), func(id string) bool { return !placed[id] })
		})
		s := left[next]
		placed[s.ID] = true
		p.messages = append(p.messages, s.Messages...)
		if !s.tells() {
			s = dressed(s, around)
			structured := len(s.Changes) > 0
			if structured && len(s.Lines) > 0 || len(p.steps) > 0 && structured != (len(p.steps[0].Changes) > 0) {
				return Plan{}, errors.New("a plan cannot mix steps with changes and steps with lines")
			}
			p.steps = append(p.steps, s)
		}
		left = slices.Delete(left, next, next+1)
	}
	return p, nil
}

func dressed(s Step, around []Middleware) Step {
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

// State is how a step ended.
type State string

const (
	// Running is a step that was started and has not ended; no result has it.
	Running State = "running"
	Done    State = "done"
	Failed  State = "failed"
	// Held is a step whose command was not started, for its guard or for a step it needs.
	Held State = "held"
	// NotStarted is a step whose command was still to come when the run was cancelled.
	NotStarted State = "not started"
)

// Result is how the step with the ID ended, and why where it is not Done. A step that is held for one before it has no error.
type Result struct {
	ID    string
	State State
	Err   error
}

// Results are those of every change, in the order of the plan.
type Results []Result

// Done says whether every step at the path or below it was done. It is false where there is none.
func (r Results) Done(path string) bool {
	found := false
	for _, one := range r {
		if one.ID != path && !strings.HasPrefix(one.ID, path+"/") {
			continue
		}
		if one.State != Done {
			return false
		}
		found = true
	}
	return found
}

// Count is how many steps ended in the state.
func (r Results) Count(state State) int {
	n := 0
	for _, one := range r {
		if one.State == state {
			n++
		}
	}
	return n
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
	for _, s := range p.steps {
		result := Result{ID: s.ID, State: Held}
		if err := ctx.Err(); err != nil {
			result = Result{s.ID, NotStarted, err}
		} else if len(s.heldBy(results)) == 0 {
			told(Result{ID: s.ID, State: Running})
			if result = s.execute(ctx); result.State == Failed {
				tool.AwaitCancel(ctx)
			}
		}
		results = append(results, result)
		told(result)
	}
	return results
}

// heldBy are the places in the results of the steps that keep s from starting.
func (s Step) heldBy(results Results) []int {
	var places []int
	for i, r := range results {
		if r.State != Done && slices.Contains(s.Needs, r.ID) {
			places = append(places, i)
		}
	}
	return places
}

func (s Step) execute(ctx context.Context) Result {
	refused := s.Guard(ctx)
	// A guard whose read was cancelled has refused nothing.
	if err := ctx.Err(); err != nil {
		return Result{s.ID, NotStarted, err}
	}
	if refused != nil {
		return Result{s.ID, Held, refused}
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
