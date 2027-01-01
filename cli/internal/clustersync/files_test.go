// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/entail"
)

func TestFilesAreCounted(t *testing.T) {
	written, removed := entail.Change{Action: entail.Create}, entail.Change{Action: entail.Remove}
	for want, changes := range map[string][]entail.Change{
		"Files: 2 written":            {written, {Action: entail.Update}},
		"Files: 1 written, 2 removed": {removed, written, removed},
		"Files: 1 removed":            {removed},
	} {
		if got := filesTitle(changes); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
