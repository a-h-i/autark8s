// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/effects"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

// fileChanges makes the changes to the project's files with write, which names what it wrote. What the files cost is said without a
// change too.
func fileChanges(f Facts, files entail.Plan, volumes Volumes, write func(context.Context) error) syncplan.Part {
	said := fileCosts(f.Cluster, files, volumes)
	if !f.Files {
		return notes(FilesStep, said)
	}
	return syncplan.Part{Name: FilesStep, Steps: []syncplan.Step{{Title: filesTitle(files.Changes), Messages: said, Run: write}}}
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

// fileCosts are what the changes to the files can cost: telemetry, the DNS of names, and what a component takes with it.
func fileCosts(cluster string, files entail.Plan, volumes Volumes) []syncplan.Message {
	said := slices.Concat(
		warnings("", effects.Retention(files.Retention)),
		warnings("", effects.StoppedDNS(cluster, files)))
	if files.RemovesTopoLVM {
		lines := append(effects.TopoLVMRemoved(cluster), volumes.lines(cluster)...)
		said = append(said, syncplan.Message{Text: lines[0], Lines: lines[1:], Warning: true})
	}
	roots := effects.TrustRoots(cluster, files.TrustRoots)
	if files.TrustRoots == entail.Remove {
		return append(said, warnings("", roots)...)
	}
	return append(said, information("", roots)...)
}

// lines name the volumes, or say why they can't be named, with what to do before they go.
func (v Volumes) lines(cluster string) []string {
	var lines []string
	switch {
	case v.Err != nil:
		// The error can quote several lines of a tool.
		lines = strings.Split(fmt.Sprintf("  could not list %s's TopoLVM volumes: %v", cluster, v.Err), "\n")
	case len(v.Held) > 0:
		lines = append(lines, fmt.Sprintf("  %s holds TopoLVM volumes:", cluster))
		for _, volume := range v.Held {
			lines = append(lines, "    "+volume)
		}
	default:
		return nil
	}
	return append(lines, "  "+effects.VolumesWarning)
}
