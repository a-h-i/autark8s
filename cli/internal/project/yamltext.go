// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"strconv"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// YAMLText is s written as a YAML string: bare where it reads back as s, on a line and between brackets, else quoted.
func YAMLText(s string) string {
	// YAML 1.1 readers refuse these bare between brackets.
	older := strings.HasPrefix(s, ":") || strings.Contains(s, "?")
	bare, err := yamledit.Marshal(s)
	if !older && err == nil && string(bare) == s+"\n" && readsAs("["+s+"]", s) {
		return s
	}
	return strconv.Quote(s)
}

// readsAs says whether the YAML text is a list of the one string.
func readsAs(text, s string) bool {
	file, err := yamledit.Parse([]byte(text))
	if err != nil {
		return false
	}
	var listed []any
	return file.Docs()[0].Decode(&listed) == nil && len(listed) == 1 && listed[0] == any(s)
}
