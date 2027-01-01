// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"context"
	"fmt"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

// fileChanges makes the changes to the project's files with write, which names what it wrote.
func fileChanges(f Facts, changes []entail.Change, write func(context.Context) error) syncplan.Part {
	part := syncplan.Part{Name: FilesStep}
	if f.Files {
		part.Steps = []syncplan.Step{{Title: filesTitle(changes), Run: write}}
	}
	return part
}

// filesTitle counts the files that are written and removed.
func filesTitle(changes []entail.Change) string {
	removed := 0
	for _, c := range changes {
		if c.Action == entail.Remove {
			removed++
		}
	}
	var counts []string
	if written := len(changes) - removed; written > 0 {
		counts = append(counts, fmt.Sprintf("%d written", written))
	}
	if removed > 0 {
		counts = append(counts, fmt.Sprintf("%d removed", removed))
	}
	return "Files: " + strings.Join(counts, ", ")
}
