// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package model is what a command holds of a project: a thing is taken from it, changed in memory and saved.
package model

import (
	"errors"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Project is the project at a root.
type Project struct {
	root   string
	faulty []string // the files that have a fault nothing used, each with what `check` would not say
	hosts  []*Host  // the opened ones
	// settings is the project file once it is opened, so that all of a command sees its changes.
	settings *Settings
	// read holds what the clusters' files read, so that each file is read once for all of them.
	read *Files
	// listed is the names that Topology read the files of; nil before it.
	listed listing
}

// Open is the project at root.
func Open(root string) *Project { return &Project{root: root, read: NewFiles()} }

// NewFiles holds no file yet, and reads each through the project, which reads it once for all that share it.
func (p *Project) NewFiles() *Files {
	files := NewFiles()
	files.shared = p.read
	return files
}

// Hosts is the names of the project's hosts, sorted.
func (p *Project) Hosts() ([]string, error) { return topology.Hosts(p.root) }

// Clusters is the names of the project's clusters, sorted.
func (p *Project) Clusters() ([]string, error) { return topology.Clusters(p.root) }

// OnFlux is the names of the clusters that have both a topology file and Flux's entry file, sorted.
func (p *Project) OnFlux() ([]string, error) {
	clusters, err := p.Clusters()
	if err != nil {
		return nil, err
	}
	entries, err := topology.EntryFiles(p.root)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(clusters, func(name string) bool {
		return !slices.ContainsFunc(entries, func(e topology.Entry) bool { return e.Cluster == name })
	}), nil
}

// VSwitches is the names of the project's vSwitches, sorted.
func (p *Project) VSwitches() ([]string, error) { return topology.VSwitchNames(p.root) }

// Elsewhere is the warning line about the faults in what was read and not used, or empty; a command asks once it has read all it uses.
func (p *Project) Elsewhere() string {
	for _, h := range p.hosts {
		p.unused(h.rel, topology.CheckOtherHostParts(h.rel, h.was, h.used...))
	}
	if len(p.faulty) == 0 {
		return ""
	}
	return "warning: this command does not use what is wrong in " + strings.Join(p.faulty, ", ") + ": run `autark8s check`"
}

// judged takes back what unused recorded of the file at rel, once a command uses all of it.
func (p *Project) judged(rel string) {
	p.faulty = slices.DeleteFunc(p.faulty, func(file string) bool { return file == rel || strings.HasPrefix(file, rel+" (") })
}

// unused records a fault in the file at rel, relative to the project, that does not stop the command.
func (p *Project) unused(rel string, fault error) {
	if fault == nil {
		return
	}
	var rule *topology.RuleError
	if errors.As(fault, &rule) {
		rel += " (" + rule.Error() + ")"
	}
	if !slices.Contains(p.faulty, rel) {
		p.faulty = append(p.faulty, rel)
	}
}
