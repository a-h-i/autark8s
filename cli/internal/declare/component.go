// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"path/filepath"

	"github.com/a-h-i/autark8s/cli/internal/component"
	"github.com/a-h-i/autark8s/cli/internal/filechange"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Component states a component that the cluster c of the project at root takes, once c holds its files in memory. A cluster that has it
// already gives no step. saved gets what was written.
func Component(root string, c *model.Cluster, name string, saved func(model.Saved)) syncplan.Part {
	s := stated{
		title:   "Component " + name,
		changes: filechange.Of(root, c.Files().Changes(), StarterFolders(c.Name(), name)...),
	}
	return s.part(c.Name(), c.Files().Dirty(), texts{c}, saved)
}

// StarterFolders are the folders of starter files the component gives the cluster, from the project's root.
func StarterFolders(cluster, name string) []string {
	var folders []string
	found, _ := component.Find(name)
	for _, starter := range found.Starters {
		folders = append(folders, filepath.ToSlash(topology.KubernetesDir("", cluster))+"/"+starter.To)
	}
	return folders
}

// NextForComponent is what to do once the component is stated: what a person adds and changes first, then the push.
func NextForComponent(todo component.Guidance) output.Next {
	var next output.Next
	for _, s := range todo.Secrets {
		next = append(next, output.Instruction{Action: "add the Secret " + s.Name, Command: "autark8s secret new " + s.File + " " + s.Keys + " --k8s-secret " + s.Name})
	}
	for _, ch := range todo.Changes {
		next = append(next, output.Instruction{Action: "in " + ch.File + ", set " + ch.What})
	}
	return append(next, output.Instruction{Action: "commit and push, and Flux applies it"})
}
