// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package syncplan

import (
	"slices"
	"strings"
	"testing"
)

func TestAStepWithMessagesAndNothingToRunIsNoChange(t *testing.T) {
	n := &noted{}
	note := n.step("note")
	note.Run, note.Messages = nil, []Message{{Text: "no credential", Warning: true}}
	files := n.step("files")
	files.Title, files.Messages = "Files", []Message{{Text: "older data goes"}}
	dns, vms := n.step("dns"), n.step("vms")
	dns.Title, vms.Title = "DNS", "Machines"
	plan, err := New(Part{Parts: []Part{
		{Name: "a", Steps: []Step{dns}},
		{Name: "b", Steps: []Step{note}},
		{Name: "c", Steps: []Step{files}},
		{Name: "d", Steps: []Step{vms}},
	}, After: map[string][]Edge{"b": {{"a", IsDone}}, "c": {{"b", IsDone}}, "d": {{"b", IsDone}}}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(plan.List(), "\n"), " 1. DNS\n 2. Files       after 1\n 3. Machines    after 1"; got != want || plan.Len() != 3 {
		t.Errorf("%d changes, listed as\n%s\nwant\n%s", plan.Len(), got, want)
	}
	var said []string
	for _, m := range plan.Messages() {
		said = append(said, m.Shown()...)
	}
	if want := []string{"no credential", "older data goes"}; !slices.Equal(said, want) {
		t.Errorf("the messages are %q, want %q", said, want)
	}
	var told []string
	if err := plan.Preview(t.Context()); err != nil {
		t.Error(err)
	}
	ended := plan.Execute(t.Context(), func(r Result) { told = append(told, r.ID) })
	if want := (Results{{"a/dns", Done, nil}, {"c/files", Done, nil}, {"d/vms", Done, nil}}); !slices.Equal(ended, want) {
		t.Errorf("ended as %v, want %v", ended, want)
	}
	if slices.Contains(told, "b/note") || slices.ContainsFunc(n.calls, func(call string) bool { return strings.HasSuffix(call, " note") }) {
		t.Errorf("the step was run: told %q, called %q", told, n.calls)
	}
}

func TestNothingWaitsForAStepWithNothingToRun(t *testing.T) {
	note := Step{ID: "note", Messages: []Message{{Text: "said"}}}
	needing := note
	needing.Needs = []string{"change"}
	for name, c := range map[string]struct {
		steps []Step
		want  string
	}{
		"a change that waits for it": {[]Step{note, {ID: "change", Needs: []string{"note"}}}, `test: step "change" waits for "note", and one of them has nothing to run`},
		"one that waits":             {[]Step{needing, {ID: "change"}}, `test: step "note" waits for "change", and one of them has nothing to run`},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := New(Part{Name: "test", Steps: c.steps}); err == nil || err.Error() != c.want {
				t.Errorf("got %v, want %s", err, c.want)
			}
		})
	}
}

func TestWhatAStepSaysDrawsNoFalseLine(t *testing.T) {
	const outside = "a\n 9. b\x1b[2K"
	const clean = "a? 9. b?[2K"
	plan := planOf(t, []Step{{Title: outside, Lines: []string{outside}, Messages: []Message{{Text: outside, Lines: []string{outside}}}, Run: (&noted{}).call("run")}})
	if got, want := plan.List(), []string{" 1. " + clean, "      " + clean}; !slices.Equal(got, want) {
		t.Errorf("listed as %q, want %q", got, want)
	}
	if got, want := plan.Messages()[0].Shown(), []string{clean, clean}; !slices.Equal(got, want) {
		t.Errorf("the message is %q, want %q", got, want)
	}
}
