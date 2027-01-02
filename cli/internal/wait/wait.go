// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package wait polls a condition until it holds or the context ends.
package wait

import (
	"context"
	"time"
)

// Until pauses between checks until one returns true with its result, or ctx expires with the last reason for waiting.
func Until(ctx context.Context, every time.Duration, check func() (bool, error)) error {
	var last error
	for ctx.Err() == nil {
		done, err := check()
		if done {
			return err
		}
		// A check cut short by the deadline tells us less than a completed one.
		if last == nil || ctx.Err() == nil {
			last = err
		}
		select {
		case <-ctx.Done():
		case <-time.After(every):
		}
	}
	if ctx.Err() == context.DeadlineExceeded && last != nil {
		return last
	}
	return ctx.Err()
}
