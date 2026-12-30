// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"strconv"

	"gopkg.in/yaml.v3"
)

// YAMLText is s written as a YAML string: bare where it reads back as s, on a line and between brackets, else quoted.
func YAMLText(s string) string {
	bare, err := yaml.Marshal(s)
	var listed []any
	if err == nil && string(bare) == s+"\n" && yaml.Unmarshal([]byte("["+s+"]"), &listed) == nil && len(listed) == 1 && listed[0] == any(s) {
		return s
	}
	return strconv.Quote(s)
}
