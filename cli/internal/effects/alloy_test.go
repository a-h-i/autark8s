// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package effects

import (
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/entail"
)

func TestTheSignalsToListAreTheOnesFound(t *testing.T) {
	for signals, want := range map[string]string{
		"metrics, traces": "list its signals, `telemetry: {signals: [metrics, traces]}`, in topology/clusters/ci.yaml",
		"":                "list what it sends in telemetry.signals in topology/clusters/ci.yaml",
	} {
		if lines := Alloy("ci", entail.Alloy{ByHand: true, HandSignals: signals}); len(lines) != 1 || !strings.Contains(lines[0], want) {
			t.Errorf("%q: %q does not say %q", signals, lines, want)
		}
	}
}
