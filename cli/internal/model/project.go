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
}

// Open is the project at root.
func Open(root string) *Project { return &Project{root: root} }

// Elsewhere is the warning line about the faults in what was read and not used, or empty.
func (p *Project) Elsewhere() string {
	if len(p.faulty) == 0 {
		return ""
	}
	return "warning: this command does not use what is wrong in " + strings.Join(p.faulty, ", ") + ": run `autark8s check`"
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
