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
func Text(text string) string { return strings.Map(char, text) }

// Name is Text that shows an empty value as "".
func Name(value string) string {
	if value == "" {
		return `""`
	}
	return Text(value)
}

// Tabbed is Text that keeps its line breaks and tabs.
func Tabbed(text string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		return char(r)
	}, text)
}

func char(r rune) rune {
	if unicode.IsPrint(r) {
		return r
	}
	return '?'
}

// Enumerate names the items in a sentence: "a", "a and b", "a, b and c".
func Enumerate(items []string) string {
	last := len(items) - 1
	if last < 1 {
		return Text(strings.Join(items, ""))
	}
	return Text(strings.Join(items[:last], ", ") + " and " + items[last])
}
