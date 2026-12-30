// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"fmt"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// checkSchema refuses a file a command is about to write at rel, a path from the project's root, that fails its schema.
func checkSchema(rel string, content []byte) error {
	if _, err := topology.Validate(rel, content); err != nil {
		return fmt.Errorf("%w\nnothing was written", err)
	}
	return nil
}
