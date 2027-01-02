// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package syncplan

import "github.com/a-h-i/autark8s/cli/internal/printable"

// Message is what the operator is told of a change: a line, and those below it that belong to it, each with its own indentation.
type Message struct {
	Text  string
	Lines []string
	// Warning says that the operator has something to do, to check or to lose; without it the message is information.
	Warning bool
	// Stderr sends it to standard error.
	Stderr bool
}

// Shown is the message as it is drawn. A line break in a text or a line draws no line of its own.
func (m Message) Shown() []string {
	shown := []string{printable.Text(m.Text)}
	for _, line := range m.Lines {
		shown = append(shown, printable.Text(line))
	}
	return shown
}
