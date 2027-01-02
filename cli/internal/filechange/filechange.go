// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package filechange says what a save does to the files of the project: the changes before it, and the results after it.
package filechange

import (
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

// Changes are changes of files, in the order of the save.
type Changes []output.Change

// Of names the files of s from the project's root.
func Of(root string, s model.Saved) Changes {
	var all Changes
	add := func(action output.Action, paths []string) {
		for _, path := range paths {
			all = append(all, output.Change{Action: action, Kind: output.File, Name: project.FromRoot(root, path)})
		}
	}
	add(output.Add, s.Created)
	add(output.Update, s.Changed)
	add(output.Remove, s.Removed)
	return all
}

// With adds the fields to the change of that name, if there is one.
func (c Changes) With(name string, fields ...output.Field) Changes {
	for i := range c {
		if c[i].Name == name {
			c[i].Fields = append(c[i].Fields, fields...)
		}
	}
	return c
}

// Replacing shows an update of the file as a replacement: nothing of what it held is kept. A new file stays one.
func (c Changes) Replacing(name string) Changes {
	for i := range c {
		if c[i].Name == name && c[i].Action == output.Update {
			c[i].Action = output.Replace
		}
	}
	return c
}

// Results are the files that were written or removed, named as Of names them.
func Results(root string, s model.Saved) []output.Part {
	var parts []output.Part
	for _, c := range Of(root, s) {
		parts = append(parts, output.Result{Action: c.Action, Kind: c.Kind, Name: c.Name})
	}
	return parts
}
