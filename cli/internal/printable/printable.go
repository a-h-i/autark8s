// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package printable replaces what a terminal would act on in text that others wrote.
package printable

import (
	"strings"
	"unicode"
)

// Text is text with what a terminal would act on replaced.
func Text(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '?'
	}, text)
}

// Lines is Text that keeps its line breaks.
func Lines(text string) string { return each(text, "\n", Text) }

// Tabbed is Lines that keeps its tabs too.
func Tabbed(text string) string { return each(text, "\t", Lines) }

func each(text, separator string, clean func(string) string) string {
	parts := strings.Split(text, separator)
	for i := range parts {
		parts[i] = clean(parts[i])
	}
	return strings.Join(parts, separator)
}
