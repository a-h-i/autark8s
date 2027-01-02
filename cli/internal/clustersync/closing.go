// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"fmt"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

// Reminder names the saved file again if the upgrade did not finish.
func (s *Snapshot) Reminder(ended syncplan.Results) []output.Part {
	if !ended.Done(SnapshotStep) || ended.Done(KubernetesStep) {
		return nil
	}
	return []output.Part{output.Message{Stderr: true, Text: "etcd snapshot saved in " + s.saved}}
}

// Closing says what a sync leaves to do: the files to commit, and the way on where one of several changes is not done.
func Closing(cluster string, ended syncplan.Results, interrupted bool) []output.Part {
	var left []output.Part
	if ended.Done(FilesStep) {
		commit := "commit and push these files: Flux applies them"
		if has(ended, VMsStep) && !ended.Done(VMsStep) {
			commit = "Commit the files, and push them once the machines are made: Flux applies what is pushed."
		}
		left = append(left, output.Message{Text: commit})
	}
	if ended.Err() != nil && len(ended) > 1 {
		left = append(left, output.Message{Stderr: true, Text: "To go on: " + wayOn(cluster, ended, interrupted)})
	}
	return left
}

func has(ended syncplan.Results, step string) bool {
	return slices.ContainsFunc(ended, func(r syncplan.Result) bool { return r.ID == step })
}

func wayOn(cluster string, ended syncplan.Results, interrupted bool) string {
	first := "fix what failed, then run"
	if interrupted {
		first = "run"
	}
	for _, step := range ended {
		if step.ID == KubernetesStep && step.State == syncplan.Failed {
			return fmt.Sprintf("%s `autark8s cluster upgrade %s`, then `autark8s cluster sync %s`. The sync lists only what is left.", first, cluster, cluster)
		}
	}
	return fmt.Sprintf("%s `autark8s cluster sync %s` again. It lists only what is left.", first, cluster)
}
