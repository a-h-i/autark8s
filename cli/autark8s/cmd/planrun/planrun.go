// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package planrun shows the operator a plan of steps, asks about it, runs it, and says what it leaves to do.
package planrun

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/output/terminal"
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
	Closing func(syncplan.Results) []output.Part
	// Session holds answers buffered while gathering the inputs to this plan.
	Session *interact.Session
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
	view := terminal.New(cmd.OutOrStdout(), cmd.ErrOrStderr())
	trace := r.Trace
	if trace == nil {
		trace = noTrace{}
	}
	if r.Plan.Len() == 0 {
		output.Show(view, Messages(r.Plan.Messages()...))
		if r.Nothing != "" {
			view.Message(output.Message{Text: r.Nothing})
		}
		return view.Err()
	}
	if err := r.Plan.Preview(cmd.Context()); err != nil {
		return err
	}
	trace.Planned(r.Plan)
	if steps := r.Plan.Steps(); steps != nil {
		output.Plan{Subject: r.Subject, Steps: steps}.Accept(view)
		output.Show(view, messageParts(r.Plan.Messages(), true))
	} else {
		view.LegacyList(r.Subject, r.Plan.Len(), r.Plan.List())
		output.Show(view, Messages(r.Plan.Messages()...))
	}
	if err := view.Err(); err != nil {
		return err
	}
	yes, err := r.ask(cmd, view, trace)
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
		output.Show(view, r.Closing(ended))
	}
	if view.Err() != nil {
		return errors.Join(err, view.Err())
	}
	return err
}

// end says how each change ended.
func (r Run) end(cmd *cobra.Command, ended syncplan.Results) {
	fmt.Fprintf(cmd.ErrOrStderr(), "\n%s: %d of %d changes done\n\n%s\n\n", r.Subject, ended.Count(syncplan.Done), r.Plan.Len(), strings.Join(r.Plan.Ended(ended), "\n"))
}

func (r Run) ask(cmd *cobra.Command, view *terminal.View, trace Trace) (bool, error) {
	session := r.Session
	if session == nil {
		session = interact.New(cmd)
	}
	given, answer := session.ApplyGiven(), "no"
	yes, err := session.ConfirmWith(func() error {
		view.Question(output.Question{Text: r.Question})
		return view.Err()
	}, r.Unchanged)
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
	view := terminal.New(cmd.OutOrStdout(), cmd.ErrOrStderr())
	return func(m syncplan.Message) { output.Show(view, Messages(m)) }
}

// Messages keeps the lines and destination of messages from a plan.
func Messages(messages ...syncplan.Message) []output.Part {
	// Legacy plan messages already carry their own warning wording.
	return messageParts(messages, false)
}

func messageParts(messages []syncplan.Message, labelWarnings bool) []output.Part {
	var parts []output.Part
	for _, m := range messages {
		part := output.Message{Text: m.Text, Stderr: m.Stderr, Warning: labelWarnings && m.Warning}
		parts = append(parts, part)
		for _, line := range m.Lines {
			part.Text = line
			part.Warning = false
			parts = append(parts, part)
		}
	}
	return parts
}
