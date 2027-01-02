// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package declare holds the strategies of the commands that declare: each changes what the project states and nothing that follows
// from it, which a sync carries out.
package declare

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

// stated is one change of what the project states, in the words of its strategy.
type stated struct {
	title    string
	changes  []output.Change
	messages []syncplan.Message
	// refuse is what the strategy refuses before the question, beside what the files themselves break; nil refuses nothing.
	refuse func() error
}

// files are changed in memory, and Save writes all that Check lets through.
type files interface {
	Check() error
	Save() (model.Saved, error)
}

// step saves the change that the files hold. saved gets what was written.
func (s stated) step(f files, saved func(model.Saved)) syncplan.Step {
	return syncplan.Step{
		Title: s.title, Changes: s.changes, Messages: s.messages,
		Preview: func(context.Context) error {
			if s.refuse != nil {
				if err := s.refuse(); err != nil {
					return err
				}
			}
			return f.Check()
		},
		Run: func(context.Context) error {
			written, err := f.Save()
			saved(written)
			return err
		},
	}
}

// Next says what to do once a change is stated: the sync of each cluster, in the order given, then one commit and push.
func Next(clusters ...string) output.Next {
	var next output.Next
	for _, cluster := range clusters {
		next = append(next, output.Instruction{Command: "autark8s cluster sync " + cluster})
	}
	return append(next, output.Instruction{Action: "commit and push"})
}

// push is the step that has Flux apply what the syncs wrote.
const push = "Commit and push."

// inOrder numbers the steps that are left.
func inOrder(steps []string) syncplan.Message {
	next := syncplan.Message{Text: "next:"}
	for i, step := range steps {
		next.Lines = append(next.Lines, fmt.Sprintf("%d. %s", i+1, step))
	}
	return next
}

// part saves the change that the files hold, when they hold one; else it has the messages alone. saved gets what was written.
func (s stated) part(name string, changed bool, f files, saved func(model.Saved)) syncplan.Part {
	part := syncplan.Part{Name: name}
	switch {
	case changed:
		part.Steps = []syncplan.Step{s.step(f, saved)}
	case len(s.messages) > 0:
		part.Steps = []syncplan.Step{{Messages: s.messages}}
	}
	return part
}

// clusterTopology is the part, named after the cluster, that saves the change the cluster holds of its topology file.
func clusterTopology(c *model.Cluster, s stated, saved func(model.Saved)) syncplan.Part {
	return s.part(c.Name(), c.Files().Dirty(), c, saved)
}

// projectFile is the part, named after autark8s.yaml, that saves the change the settings hold of it.
func projectFile(settings *model.Settings, s stated, saved func(model.Saved)) syncplan.Part {
	return s.part(project.File, settings.Dirty(), settingsFile{settings}, saved)
}

// settingsFile is the settings as files.
type settingsFile struct{ *model.Settings }

func (f settingsFile) Save() (model.Saved, error) { return f.SaveFile() }

// Listed is the names of a list for a person.
func Listed(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

// noChange says which of the names that were given the cluster lists already, or does not list.
func noChange(cluster string, change model.ListChange) []syncplan.Message {
	same := change.NoChange
	if len(same) == 0 {
		return nil
	}
	text := cluster + " does not list " + Listed(same)
	if slices.Contains(change.Is, same[0]) {
		text = cluster + " lists " + Listed(same) + " already"
	}
	return []syncplan.Message{{Text: text}}
}

func listChange(key string, change model.ListChange) output.Change {
	list := output.Change{Action: output.Update, Kind: output.List, Name: key}
	for _, name := range change.Changed {
		member := output.Field{}
		if slices.Contains(change.Is, name) {
			member.Is = output.Known(name)
		} else {
			member.Was = output.Known(name)
		}
		list.Fields = append(list.Fields, member)
	}
	return list
}

func withSetting(c []output.Change, parent, key, was, is string) []output.Change {
	var fields settingFields
	fields.add(key, optional(was), optional(is))
	if len(fields) == 0 {
		return c
	}
	return append(c, output.Change{Action: output.Update, Kind: output.Setting, Name: parent, Fields: fields})
}
