// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package syncplan holds a plan of steps and runs it. It knows nothing of clusters.
package syncplan

import (
	"context"
	"slices"
)

// Step is one change: a command and the queries around it.
type Step struct {
	ID string
	// Preview runs before the question.
	Preview func(context.Context) error
	// Run is the command.
	Run func(context.Context) error
	// Verify runs after a command that ended well; its error fails the step.
	Verify func(context.Context) error
}

// Plan is steps in the order they run. It can't be changed.
type Plan struct {
	steps []Step
}

func New(steps ...Step) Plan { return Plan{slices.Clone(steps)} }

// State is how a step ended.
type State string

const (
	Done   State = "done"
	Failed State = "failed"
)

// Result is how the step with the ID ended, and why where it is not Done.
type Result struct {
	ID    string
	State State
	Err   error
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

// Execute runs the steps one at a time, each once the one before it is done, and returns how each that ran ended.
func (p Plan) Execute(ctx context.Context) []Result {
	var results []Result
	for _, s := range p.steps {
		result := s.execute(ctx)
		results = append(results, result)
		if result.State != Done {
			break
		}
	}
	return results
}

func (s Step) execute(ctx context.Context) Result {
	err := s.Run(ctx)
	if err == nil {
		err = s.Verify(ctx)
	}
	if err != nil {
		return Result{s.ID, Failed, err}
	}
	return Result{ID: s.ID, State: Done}
}
