// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// VolumeRule rewrites the prevent_destroy rule of the AGENTS.md v0.1.0's init writes to v0.2.0's rule on plans that delete a
// volume. A rule a person changed is named and left as it is.
type VolumeRule struct{}

const newVolumeRule = "**Never apply a plan that deletes a volume** the person hasn't confirmed."

// Apply rewrites the rule and returns AGENTS.md when that changed it.
func (VolumeRule) Apply(env Env) ([]string, error) {
	const file = "AGENTS.md"
	changed, err := RenameText{Path: file, Pairs: [][2]string{{"**Never remove a `prevent_destroy`** to get an apply through.", newVolumeRule}}}.Apply(env)
	if err != nil {
		return changed, err
	}
	doc, err := os.ReadFile(filepath.Join(env.Root, file))
	if errors.Is(err, fs.ErrNotExist) {
		return changed, nil
	}
	text := string(doc)
	if err == nil && strings.Contains(text, "prevent_destroy") && !strings.Contains(text, newVolumeRule) {
		fmt.Fprintf(env.Out, "left the `prevent_destroy` rule in %s as it is: it is not as autark8s wrote it, and the volumes no longer carry `prevent_destroy`; the rule is now: %s\n", file, newVolumeRule)
	}
	return changed, err
}
