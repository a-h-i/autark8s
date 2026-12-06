// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package flags

import (
	"fmt"
	"io"

	"github.com/a-h-i/autark8s/cli/internal/project"
)

// RenderSOPS rewrites the project's SOPS configuration and tells out what a person does next.
func RenderSOPS(out io.Writer, root string) error {
	changed, err := project.RenderSOPS(root)
	if err != nil {
		return err
	}
	if !changed {
		fmt.Fprintf(out, "%s is current\n", project.SOPSFile)
		return nil
	}
	fmt.Fprintf(out, "wrote %s\n", project.SOPSFile)
	fmt.Fprintln(out, "next: re-encrypt every secret to the new recipients, as an admin who can decrypt them:")
	fmt.Fprintln(out, "  git ls-files -z '*.sops.yaml' ':!:.sops.yaml' | xargs -0 -n1 sops updatekeys -y")
	return nil
}
