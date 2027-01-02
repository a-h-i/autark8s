// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package effects

import (
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/entail"
)

func TestOnlyASyncOfTheControlPlanesSaysThatTheAccessGoes(t *testing.T) {
	removed := entail.Snapshots{Action: entail.Remove}
	const claim = "and its access to the Talos API"
	if said := strings.Join(Snapshots("small", removed, false), "\n"); !strings.Contains(said, claim) {
		t.Errorf("a full sync says %q, want it to name the access", said)
	}
	if said := strings.Join(Snapshots("small", removed, true), "\n"); strings.Contains(said, claim) {
		t.Errorf("a run on the files alone says %q, which it doesn't do", said)
	}
}
