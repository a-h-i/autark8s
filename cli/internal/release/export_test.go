// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package release

import (
	"testing"
	"time"
)

// ShortenLimits sets how long an attempt and all of them may take, with a first wait of a few milliseconds.
func ShortenLimits(t *testing.T, attempt, total time.Duration) {
	t.Helper()
	before := limits
	limits.attempt, limits.total, limits.wait = attempt, total, 4*time.Millisecond
	t.Cleanup(func() { limits = before })
}
