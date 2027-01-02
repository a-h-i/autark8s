// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package planrun shows the operator a plan of steps, asks about it, runs it, and says what it leaves to do.
package planrun

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

// Run is one run of a plan, in the words of its command.
type Run struct {
	Plan syncplan.Plan
	// Subject is what the plan changes, such as a cluster: it heads the list.
	Subject string
	// Nothing is said of a plan without a change, after its messages; it may be empty.
	Nothing string
	// Question is the whole question, and Unchanged says what a no leaves.
	Question, Unchanged string
	// Closing is what to say once the steps have ended, well or not, in order; nil says nothing.
	Closing func(syncplan.Results) []syncplan.Message
	// Trace may be nil.
	Trace Trace
}

// Trace records a run.
type Trace interface {
	Planned(syncplan.Plan)
	Answered(question, answer string)
	Step(syncplan.Result)
}

type noTrace struct{}

func (noTrace) Planned(syncplan.Plan)   {}
func (noTrace) Answered(string, string) {}
func (noTrace) Step(syncplan.Result)    {}

// Shown is the error of a run that has told the operator how it ended, this error included.
type Shown struct{ Err error }

func (s *Shown) Error() string { return s.Err.Error() }

func (s *Shown) Unwrap() error { return s.Err }

// Do previews the plan, lists it with its messages below, asks, and runs it after a yes. Its error is that of the preview, the question
// or the first step that has one: a Shown where the plan has several changes. A plan without a change shows its messages and asks nothing.
func (r Run) Do(cmd *cobra.Command) error {
	out, trace := cmd.OutOrStdout(), r.Trace
	if trace == nil {
		trace = noTrace{}
	}
	if r.Plan.Len() == 0 {
		show(cmd, r.Plan.Messages())
		if r.Nothing != "" {
			fmt.Fprintln(out, r.Nothing)
		}
		return nil
	}
	if err := r.Plan.Preview(cmd.Context()); err != nil {
		return err
	}
	trace.Planned(r.Plan)
	r.list(cmd)
	yes, err := r.ask(cmd, trace)
	if err != nil || !yes {
		return err
	}
	ended := r.Plan.Execute(cmd.Context(), trace.Step)
	err = ended.Err()
	if err != nil && r.Plan.Len() > 1 {
		r.end(cmd, ended)
		err = &Shown{err}
	}
	if r.Closing != nil {
		show(cmd, r.Closing(ended))
	}
	return err
}

// end says how each change ended.
func (r Run) end(cmd *cobra.Command, ended syncplan.Results) {
	fmt.Fprintf(cmd.ErrOrStderr(), "\n%s: %d of %d changes done\n\n%s\n\n", r.Subject, ended.Count(syncplan.Done), r.Plan.Len(), strings.Join(r.Plan.Ended(ended), "\n"))
}

func (r Run) list(cmd *cobra.Command) {
	out := cmd.OutOrStdout()
	changes := "1 change"
	if n := r.Plan.Len(); n > 1 {
		changes = fmt.Sprintf("%d changes", n)
	}
	fmt.Fprintf(out, "\n%s: %s\n\n%s\n\n", r.Subject, changes, strings.Join(r.Plan.List(), "\n"))
	if r.Plan.Len() > 1 {
		fmt.Fprint(out, "What needs a step that fails is held, and the rest goes on.\n\n")
	}
	show(cmd, r.Plan.Messages())
}

func (r Run) ask(cmd *cobra.Command, trace Trace) (bool, error) {
	session := interact.New(cmd)
	given, answer := session.ApplyGiven(), "no"
	yes, err := session.Confirm(r.Question, r.Unchanged)
	switch {
	case err != nil:
		answer = "no answer"
	case given:
		answer = "yes, by --apply"
	case yes:
		answer = "yes"
	case !session.CanConfirm():
		answer = "not asked, without a terminal or --apply"
	}
	trace.Answered(r.Question, answer)
	return yes, err
}

// Tell shows each message it gets at once, for a strategy whose messages come out of the run.
func Tell(cmd *cobra.Command) func(syncplan.Message) {
	return func(m syncplan.Message) { show(cmd, []syncplan.Message{m}) }
}

func show(cmd *cobra.Command, messages []syncplan.Message) {
	for _, m := range messages {
		to := cmd.OutOrStdout()
		if m.Stderr {
			to = cmd.ErrOrStderr()
		}
		for _, line := range m.Shown() {
			fmt.Fprintln(to, line)
		}
	}
}
