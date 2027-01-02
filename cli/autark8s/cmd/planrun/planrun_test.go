// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package planrun

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/output"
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
		Closing: func(ended syncplan.Results) []output.Part {
			if !ended.Done("settings") || ended.Done("files") {
				t.Errorf("the closing lines got %v", ended)
			}
			return []output.Part{output.Message{Text: "run `autark8s cluster sync a`"}, output.Message{Text: "it is not finished", Stderr: true}, output.Message{Text: "run `autark8s host configure`"}}
		},
	}.Do(cmd)
	if shown, ok := err.(*Shown); !ok || shown.Err != refused {
		t.Errorf("got the error %#v", err)
	}
	want := "\nthe project: 2 changes\n\n 1. Settings\n 2. Files\n\nWhat needs a step that fails is held, and the rest goes on.\n\n" +
		"run `autark8s cluster sync a`\nrun `autark8s host configure`\n"
	if out.String() != want {
		t.Errorf("standard output:\n%s\nwant:\n%s", out, want)
	}
	if want := "\nthe project: 1 of 2 changes done\n\n 1. done     Settings\n 2. FAILED   Files\n               the disk is full\n\nit is not finished\n"; errOut.String() != want {
		t.Errorf("standard error %q, want %q", errOut, want)
	}
}

func TestARunOfOneChangeAndOneThatIsAllDoneEndWithoutAList(t *testing.T) {
	t.Parallel()
	refused := errors.New("the disk is full")
	broken := syncplan.Step{ID: "files", Title: "Files", Lines: []string{"a", "b"}, Run: func(context.Context) error { return refused }}
	for name, c := range map[string]struct {
		plan syncplan.Plan
		want error
	}{
		"one change that fails": {plan(t, broken), refused},
		"all done":              {plan(t, syncplan.Step{ID: "settings", Title: "Settings"}, syncplan.Step{ID: "files", Title: "Files"}), nil},
	} {
		cmd, _, errOut := command(t)
		if err := (Run{Plan: c.plan, Subject: "ci", Question: "make these changes to ci?"}).Do(cmd); err != c.want {
			t.Errorf("%s: got %#v, want %v", name, err, c.want)
		}
		if errOut.String() != "" {
			t.Errorf("%s: standard error %q", name, errOut)
		}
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
		Subject: "ci", Nothing: "nothing changed", Question: "make these changes to ci?", Trace: noTraceWanted{t},
	}.Do(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if want := "ci sends traces already\nthese stay:\n  logs\nnothing changed\n"; out.String() != want {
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
			Preview: func(context.Context) error { _, err := io.WriteString(out, "preview finished\n"); return err },
			Run:     func(context.Context) error { ran = true; return nil }}),
		Subject: "ci", Question: "make these changes to ci?", Unchanged: "nothing changed",
	}.Do(cmd)
	if err != nil || ran {
		t.Errorf("got %v, ran %t", err, ran)
	}
	if want := "\nci: 1 change\n\n 1. Files\n\npreview finished\nolder data is deleted\nmake these changes to ci? [y/N] "; !strings.HasPrefix(out.String(), want) {
		t.Errorf("standard output:\n%s\nwant it to start with:\n%s", out, want)
	}
}

func TestABrokenListStopsEvenApply(t *testing.T) {
	cmd, _, _ := command(t)
	cmd.SetOut(brokenOutput{})
	err := Run{Plan: plan(t, syncplan.Step{
		Title: "test",
		Preview: func(context.Context) error {
			t.Error("previewed a plan whose list could not be written")
			return nil
		},
		Run: func(context.Context) error { t.Error("ran a plan whose list could not be written"); return nil },
	})}.Do(cmd)
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("got %v", err)
	}
}

func TestABrokenMessageStopsEvenApply(t *testing.T) {
	cmd, out, _ := command(t)
	cmd.SetErr(brokenOutput{})
	var previewed bool
	err := Run{Subject: "ci", Plan: plan(t, syncplan.Step{
		Title:    "Files",
		Messages: []syncplan.Message{{Text: "this deletes data", Stderr: true}},
		Preview:  func(context.Context) error { previewed = true; return nil },
		Run:      func(context.Context) error { t.Error("ran after a message could not be written"); return nil },
	})}.Do(cmd)
	if !errors.Is(err, io.ErrClosedPipe) || !previewed || out.String() != "\nci: 1 change\n\n 1. Files\n\n" {
		t.Errorf("got %v, previewed %t, printed %q", err, previewed, out)
	}
}

type brokenOutput struct{}

func (brokenOutput) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestBrokenClosingOutputKeepsTheStepOutcome(t *testing.T) {
	for _, outcome := range []error{nil, errors.New("step failed")} {
		cmd, _, _ := command(t)
		cmd.SetErr(brokenOutput{})
		err := Run{
			Plan: plan(t, syncplan.Step{Title: "test", Run: func(context.Context) error { return outcome }}),
			Closing: func(syncplan.Results) []output.Part {
				return []output.Part{output.Message{Text: "finished", Stderr: true}}
			},
		}.Do(cmd)
		if err != outcome {
			t.Fatalf("got %v, want %v", err, outcome)
		}
	}
}
