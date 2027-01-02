// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

func TestASyncEndsWithWhatIsLeftToDo(t *testing.T) {
	broken := errors.New("broken")
	done := func(step string) syncplan.Result { return syncplan.Result{ID: step, State: syncplan.Done} }
	failed := func(step string) syncplan.Result {
		return syncplan.Result{ID: step, State: syncplan.Failed, Err: broken}
	}
	held := func(step string) syncplan.Result { return syncplan.Result{ID: step, State: syncplan.Held} }
	commit := output.Message{Text: "commit and push these files: Flux applies them"}
	wait := output.Message{Text: "Commit the files, and push them once the machines are made: Flux applies what is pushed."}
	goOn := func(text string) output.Message {
		return output.Message{Stderr: true, Text: "To go on: " + text}
	}
	const sync = "`autark8s cluster sync ci` again. It lists only what is left."
	const upgrade = "`autark8s cluster upgrade ci`, then `autark8s cluster sync ci`. The sync lists only what is left."
	for name, c := range map[string]struct {
		ended       syncplan.Results
		interrupted bool
		want        []output.Part
	}{
		"the machines are held":        {syncplan.Results{done(FilesStep), {ID: VMsStep, State: syncplan.Held, Err: broken}}, false, []output.Part{wait, goOn("fix what failed, then run " + sync)}},
		"Ctrl-C before the machines":   {syncplan.Results{done(FilesStep), {ID: VMsStep, State: syncplan.NotStarted, Err: context.Canceled}}, true, []output.Part{wait, goOn("run " + sync)}},
		"another change failed":        {syncplan.Results{failed(DNSStep), done(FilesStep)}, false, []output.Part{commit, goOn("fix what failed, then run " + sync)}},
		"all done":                     {syncplan.Results{done(FilesStep), done(VMsStep)}, false, []output.Part{commit}},
		"nothing for the operator":     {syncplan.Results{done(DNSStep), done(VMsStep)}, false, nil},
		"the only change failed":       {syncplan.Results{failed(VMsStep)}, false, nil},
		"the machines failed":          {syncplan.Results{done(KubernetesStep), done(FilesStep), failed(VMsStep)}, false, []output.Part{wait, goOn("fix what failed, then run " + sync)}},
		"the files failed":             {syncplan.Results{failed(FilesStep), held(VMsStep)}, false, []output.Part{goOn("fix what failed, then run " + sync)}},
		"the upgrade failed":           {syncplan.Results{failed(KubernetesStep), held(VMsStep)}, false, []output.Part{goOn("fix what failed, then run " + upgrade)}},
		"the upgrade was refused":      {syncplan.Results{{ID: KubernetesStep, State: syncplan.Held, Err: broken}, held(FilesStep)}, false, []output.Part{goOn("fix what failed, then run " + sync)}},
		"Ctrl-C during the upgrade":    {syncplan.Results{failed(KubernetesStep), {ID: VMsStep, State: syncplan.NotStarted, Err: context.Canceled}}, true, []output.Part{goOn("run " + upgrade)}},
		"Ctrl-C while machines change": {syncplan.Results{done(FilesStep), failed(VMsStep)}, true, []output.Part{wait, goOn("run " + sync)}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := Closing("ci", c.ended, c.interrupted); !slices.Equal(got, c.want) {
				t.Errorf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}
