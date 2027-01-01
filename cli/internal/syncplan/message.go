// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package syncplan

// Message is what the operator is told of a change, in one or more lines without a newline at the end.
type Message struct {
	Text string
	// Stderr sends it to standard error.
	Stderr bool
}
