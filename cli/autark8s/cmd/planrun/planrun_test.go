// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package planrun

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

// command is one that was given --apply, with its two streams.
func command(t *testing.T) (cmd *cobra.Command, out, errOut *bytes.Buffer) {
	t.Helper()
	cmd, out, errOut = &cobra.Command{}, &bytes.Buffer{}, &bytes.Buffer{}
	interact.AddApply(cmd)
	if err := cmd.Flags().Set("apply", "true"); err != nil {
		t.Fatal(err)
	}
	cmd.SetContext(t.Context())
	cmd.SetIn(strings.NewReader(""))
	cmd.SetOut(out)
	cmd.SetErr(errOut)
	return cmd, out, errOut
}

func plan(t *testing.T, steps ...syncplan.Step) syncplan.Plan {
	t.Helper()
	p, err := syncplan.New(syncplan.Part{Name: "test", Steps: steps})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestACommandNamesItsSubjectAndClosesWithItsOwnLinesInOrder(t *testing.T) {
	t.Parallel()
	cmd, out, errOut := command(t)
	refused := errors.New("the disk is full")
	err := Run{
		Plan: plan(t,
			syncplan.Step{ID: "settings", Title: "Settings"},
			syncplan.Step{ID: "files", Title: "Files", Run: func(context.Context) error { return refused }}),
		Subject: "the project", Question: "make these changes to the project?",
		Closing: func(ended syncplan.Results) []syncplan.Message {
			if !ended.Done("settings") || ended.Done("files") {
				t.Errorf("the closing lines got %v", ended)
			}
			return []syncplan.Message{{Text: "run `autark8s cluster sync a`"}, {Text: "it is not finished", Stderr: true}, {Text: "run `autark8s host configure`"}}
		},
	}.Do(cmd)
	if !errors.Is(err, refused) {
		t.Errorf("got the error %v", err)
	}
	want := "\nthe project: 2 changes\n\n 1. Settings\n 2. Files\n\nIf a step fails, those after it are not started.\n\n" +
		"run `autark8s cluster sync a`\nrun `autark8s host configure`\n"
	if out.String() != want {
		t.Errorf("standard output:\n%s\nwant:\n%s", out, want)
	}
	if want := "it is not finished\n"; errOut.String() != want {
		t.Errorf("standard error %q, want %q", errOut, want)
	}
}

func TestAPlanWithoutAStepAsksNothing(t *testing.T) {
	t.Parallel()
	cmd, out, _ := command(t)
	if err := (Run{Plan: plan(t), Subject: "ci", Nothing: "nothing changed", Question: "make them?"}).Do(cmd); err != nil {
		t.Fatal(err)
	}
	if want := "nothing changed\n"; out.String() != want {
		t.Errorf("got %q, want %q", out, want)
	}
}

// noTraceWanted fails the test when a run is recorded.
type noTraceWanted struct{ t *testing.T }

func (n noTraceWanted) Planned(syncplan.Plan)   { n.t.Error("a plan is recorded") }
func (n noTraceWanted) Answered(string, string) { n.t.Error("a question is recorded") }
func (n noTraceWanted) Step(syncplan.Result)    { n.t.Error("a step is recorded") }

func TestAPlanThatOnlySaysSomethingShowsItAndAsksNothing(t *testing.T) {
	t.Parallel()
	cmd, out, errOut := command(t)
	err := Run{
		Plan: plan(t, syncplan.Step{Messages: []syncplan.Message{
			{Text: "ci sends traces already"}, {Text: "no node answers", Stderr: true}, {Text: "these stay:", Lines: []string{"  logs"}},
		}}),
		Subject: "ci", Question: "make these changes to ci?", Trace: noTraceWanted{t},
	}.Do(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if want := "ci sends traces already\nthese stay:\n  logs\n"; out.String() != want {
		t.Errorf("standard output %q, want %q", out, want)
	}
	if want := "no node answers\n"; errOut.String() != want {
		t.Errorf("standard error %q, want %q", errOut, want)
	}
}

func TestTheMessagesOfAChangeStandBetweenTheListAndTheQuestion(t *testing.T) {
	t.Parallel()
	cmd, out, _ := command(t)
	if err := cmd.Flags().Set("apply", "false"); err != nil {
		t.Fatal(err)
	}
	cmd.SetIn(interact.AsTerminal(strings.NewReader("n\n")))
	cmd.SetErr(out)
	ran := false
	err := Run{
		Plan: plan(t, syncplan.Step{Title: "Files", Messages: []syncplan.Message{{Text: "older data is deleted"}},
			Run: func(context.Context) error { ran = true; return nil }}),
		Subject: "ci", Question: "make these changes to ci?", Unchanged: "nothing changed",
	}.Do(cmd)
	if err != nil || ran {
		t.Errorf("got %v, ran %t", err, ran)
	}
	if want := "\nci: 1 change\n\n 1. Files\n\nolder data is deleted\nmake these changes to ci? [y/N] "; !strings.HasPrefix(out.String(), want) {
		t.Errorf("standard output:\n%s\nwant it to start with:\n%s", out, want)
	}
}
