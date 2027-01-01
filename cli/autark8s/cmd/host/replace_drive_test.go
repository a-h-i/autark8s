// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/prove"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func TestTheQuestionSaysEraseOnlyWhenSomethingIsErased(t *testing.T) {
	fill := driveFill{Good: shownDrive{ID: "good"}, New: shownDrive{ID: "new"}, Erases: true}
	if got, want := fill.question("m"), "erase new on m, and fill it from good?"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	fill.Erases = false
	if got, want := fill.question("m"), "go on filling new on m from good? Nothing is erased"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTheDriveThatIsCopiedFromIsNeverTheOneLeftOutOfTheProof(t *testing.T) {
	for good, replaced := range map[string]string{"first": "second", "second": "first"} {
		fill := driveFill{Good: shownDrive{ID: good}, Drives: []string{"first", "second"}}
		if got := fill.replaced(); got != replaced {
			t.Errorf("copied from %s: the proof leaves out %s, want %s", good, got, replaced)
		}
	}
}

func TestCtrlCDuringAChangeSaysThatTheSameCommandGoesOn(t *testing.T) {
	env, err := tool.For(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, interrupt := context.WithCancel(t.Context())
	interrupt()
	for name, c := range map[string]struct {
		change func(*driveReplacement) error
		goesOn string
	}{
		"--old": {func(r *driveReplacement) error {
			return r.takeOutShown(ctx, driveTakeOut{}, map[string]any{})
		}, "takes out only what is still in an array"},
		"--new": {func(r *driveReplacement) error {
			_, err := r.fillRounds(ctx, driveFill{}, prove.Stays{}, map[string]any{})
			return err
		}, "erases nothing that was copied"},
	} {
		t.Run(name, func(t *testing.T) {
			var errOut bytes.Buffer
			err := c.change(&driveReplacement{env: env, host: topology.Host{Name: "m"}, out: io.Discard, errOut: &errOut})
			if !errors.Is(err, context.Canceled) {
				t.Errorf("got %v, want %v", err, context.Canceled)
			}
			want := "\nThe run was cut off. Once m answers, give the same command again: it goes on where it was, and " + c.goesOn + ".\n"
			if got := errOut.String(); got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}
