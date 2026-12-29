// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import "strconv"

// yamlName quotes a name that YAML would otherwise read as a boolean or a null.
func yamlName(name string) string {
	switch name {
	case "true", "false", "null":
		return strconv.Quote(name)
	}
	return name
}
