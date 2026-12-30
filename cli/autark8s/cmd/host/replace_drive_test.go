// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import "testing"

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
