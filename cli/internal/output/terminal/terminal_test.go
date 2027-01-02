// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package terminal_test

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/output/terminal"
)

func TestPartsStayOnTheirLinesAndStreams(t *testing.T) {
	var out, diagnostics bytes.Buffer
	view := terminal.New(&out, &diagnostics)
	parts := []output.Part{
		output.Plan{Subject: "project", Steps: []output.Step{{Name: "first", Number: 1}, {Name: "one\nmore", Number: 2, After: []int{1}, Changes: []output.Change{
			{Action: output.Update, Kind: output.Setting, Name: "config", Fields: []output.Field{{Name: "key", Was: output.Secret(), Is: output.Unknown()}}},
		}}, {Name: "two", Number: 3, After: []int{1, 2}}}},
		output.Message{Text: "check\rit", Warning: true, Stderr: true},
		output.Question{Text: "go?"},
		output.Result{Action: output.Add, Kind: "file", Name: "new\tfile"},
		output.Next{{Command: "run", Condition: "if ready"}, {Action: "commit"}, {Command: "go", Action: "start", Condition: "then", Copy: "a\nkey"}},
		output.Next{{Action: "stop", Command: "halt", Copy: "b"}},
		output.Next{},
		output.Table{Header: []string{"name", "owner"}, Rows: [][]string{{"a\nb", ""}}},
	}
	for _, part := range parts {
		part.Accept(view)
	}
	if err := view.Err(); err != nil {
		t.Fatal(err)
	}
	want := "\nproject: 3 changes\n\n 1. first\n 2. one?more    after 1\n      set config.key to (not known yet), in place of (secret)\n 3. two         after 1, 2\n\nWhat needs a step that fails is held, and the rest goes on.\n\ncreated new?file\nnext:\n 1. if ready: `run`\n 2. commit\n 3. then: start: `go`\n    a?key\nnext: stop: `halt`\n    b\nname  owner\na?b   -\n"
	if out.String() != want || diagnostics.String() != "warning: check?it\ngo? [y/N] " {
		t.Fatalf("out %q, diagnostics %q", out.String(), diagnostics.String())
	}
}

func TestOnlyMatchingChangesWithoutLossShareALine(t *testing.T) {
	var out bytes.Buffer
	view := terminal.New(&out, &out)
	view.Plan(output.Plan{Subject: "project", Steps: []output.Step{{Name: "cleanup", Number: 1, Changes: []output.Change{
		{Action: output.Update, Kind: "machine config", Name: "a"},
		{Action: output.Update, Kind: "machine config", Name: "b"},
		{Action: output.Update, Kind: "machine config", Name: "c"},
		{Action: output.Restart, Kind: "node", Name: "a"},
		{Action: output.Remove, Kind: "node", Name: "a"},
		{Action: output.Remove, Kind: "node", Name: "b"},
		{Action: output.Remove, Kind: "volume", Name: "a"},
		{Action: output.Remove, Kind: "volume", Name: "b", Loses: true},
		{Action: output.Remove, Kind: "volume", Name: "c", Loses: true},
	}}}})
	want := "\nproject: 1 change\n\n 1. cleanup\n" +
		"      update machine config a, b and c\n" +
		"      RESTART node a\n" +
		"      remove node a and b\n" +
		"      remove volume a\n" +
		"      LOSES DATA: remove volume b\n" +
		"      LOSES DATA: remove volume c\n\n"
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}

func TestAClosedOutputDoesNotSilenceWarnings(t *testing.T) {
	reader, writer := io.Pipe()
	reader.Close()
	var diagnostics bytes.Buffer
	view := terminal.New(writer, &diagnostics)
	view.Result(output.Result{Action: output.Update, Kind: output.File, Name: "settings"})
	view.Message(output.Message{Text: "run again", Stderr: true, Warning: true})
	if diagnostics.String() != "warning: run again\n" || !errors.Is(view.Err(), io.ErrClosedPipe) {
		t.Fatalf("diagnostics %q, error %v", diagnostics.String(), view.Err())
	}
}
