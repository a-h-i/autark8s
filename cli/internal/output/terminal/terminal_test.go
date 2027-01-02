// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package terminal_test

import (
	"bytes"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/output/terminal"
)

func TestPartsStayOnTheirLinesAndStreams(t *testing.T) {
	var out, diagnostics bytes.Buffer
	view := terminal.New(&out, &diagnostics)
	parts := []output.Part{
		output.Step{Name: "one\nmore", Number: 2, After: []int{1}, Changes: []output.Change{
			{Action: output.ChangeExisting, Kind: "file", Name: "config", Fields: []output.Field{{Name: "key", Was: output.Secret(), Is: output.Unknown()}}},
		}},
		output.Message{Text: "check\rit", Warning: true, Stderr: true},
		output.Question{Text: "go?"},
		output.Result{Action: output.Add, Kind: "file", Name: "new\tfile"},
		output.Next{{Command: "run", Condition: "if ready"}, {Action: "commit"}},
		output.Table{Header: []string{"name", "owner"}, Rows: [][]string{{"a\nb", ""}}},
	}
	for _, part := range parts {
		part.Accept(view)
	}
	if err := view.Err(); err != nil {
		t.Fatal(err)
	}
	want := " 2. one?more    after 1\n      would set config.key to (not known yet), in place of (secret)\ncreated new?file\nnext: if ready: `run`\nnext: commit\nname  owner\na?b   -\n"
	if out.String() != want || diagnostics.String() != "check?it\ngo? [y/N] " {
		t.Fatalf("out %q, diagnostics %q", out.String(), diagnostics.String())
	}
}
