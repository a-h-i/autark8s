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
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/model"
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

// Do lists and previews the plan, shows its messages, asks, and runs it after a yes.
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
	trace.Planned(r.Plan)
	steps := r.Plan.Steps()
	if steps != nil {
		output.Plan{Subject: r.Subject, Steps: steps}.Accept(view)
	} else {
		view.LegacyList(r.Subject, r.Plan.Len(), r.Plan.List())
	}
	if err := view.Err(); err != nil {
		return err
	}
	if err := r.Plan.Preview(cmd.Context()); err != nil {
		view.Message(output.Message{Text: "No planned changes were applied.", Stderr: true})
		return err
	}
	output.Show(view, messageParts(r.Plan.Messages(), steps != nil))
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
	return err
}

// Declared runs the one change of what the project states, and ends with next once it is made.
func Declared(cmd *cobra.Command, p *model.Project, subject string, change syncplan.Part, next ...output.Part) error {
	plan, err := syncplan.New(change)
	if err != nil {
		return err
	}
	report.Elsewhere(cmd.ErrOrStderr(), p)
	return Run{
		Plan: plan, Subject: subject, Nothing: "nothing changed",
		Question: "make this change to " + subject + "?", Unchanged: "nothing changed",
		Closing: func(ended syncplan.Results) []output.Part {
			if ended.Err() != nil {
				return nil
			}
			return next
		},
	}.Do(cmd)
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
