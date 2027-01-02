// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/component"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Component states a component that the cluster c of the project at root takes, once c holds its files in memory. A cluster that has it
// already gives no step. saved gets what was written.
func Component(root string, c *model.Cluster, name string, saved func(model.Saved)) syncplan.Part {
	s := stated{
		title: "Component " + name + ", in " + filepath.ToSlash(topology.KubernetesDir("", c.Name())) + "/",
		lines: componentLines(topology.KubernetesDir(root, c.Name()), name, c.Files().Changes()),
	}
	return s.part(c.Name(), c.Files().Dirty(), c, saved)
}

// componentLines are a line for each new folder of starter files, then one for each file that lists the component, as paths in folder.
func componentLines(folder, name string, planned model.Saved) []string {
	var lines []string
	found, _ := component.Find(name)
	for _, starter := range found.Starters {
		files := 0
		for _, path := range planned.Created {
			if strings.HasPrefix(path, filepath.Join(folder, filepath.FromSlash(starter.To))+string(filepath.Separator)) {
				files++
			}
		}
		if files > 0 {
			lines = append(lines, fmt.Sprintf("%s/: %s, yours to edit", starter.To, counted(files, "starter file")))
		}
	}
	for _, path := range planned.Changed {
		lines = append(lines, strings.TrimPrefix(filepath.ToSlash(path), filepath.ToSlash(folder)+"/")+": lists it")
	}
	return lines
}

// NextForComponent says what to do once the component is stated: what a person adds and changes first, then the push.
func NextForComponent(todo component.Guidance) []syncplan.Message {
	var lines []string
	for _, s := range todo.Secrets {
		lines = append(lines, fmt.Sprintf("  add     %s: the Secret %s, with %s", s.File, s.Name, s.Keys))
	}
	for _, ch := range todo.Changes {
		lines = append(lines, fmt.Sprintf("  change  %s: %s", ch.File, ch.What))
	}
	if len(todo.Secrets) > 0 {
		lines = append(lines, "  a secret's file, with empty values to fill in: autark8s secret new <file> <key>... --k8s-secret <namespace>/<name>")
	}
	next := syncplan.Message{Text: "next: commit and push, and Flux applies it"}
	if len(lines) == 0 {
		return []syncplan.Message{next}
	}
	return []syncplan.Message{{Text: "before you push:", Lines: lines}, next}
}
