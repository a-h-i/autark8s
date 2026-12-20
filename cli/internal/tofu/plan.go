// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Plan is a saved plan, read once into its resource changes.
type Plan struct {
	Changes []Change
}

// Change is one resource change, with its scope before the change when it had one.
type Change struct {
	Address, Type, Name string
	Index               any
	Actions             []string
	// Scope is a role assignment's scope; the rest of a resource's values, secrets among them, is not kept.
	Scope string
}

// ReadPlan reads the plan saved in file into its resource changes. The plan's JSON holds secrets: no error repeats it.
func (r Root) ReadPlan(ctx context.Context, file string) (Plan, error) {
	raw, err := r.env.Output(ctx, nil, "tofu", r.args("show", "-json", file)...)
	if err != nil {
		return Plan{}, fmt.Errorf("reading the plan: %w", err)
	}
	var plan struct {
		FormatVersion   string `json:"format_version"`
		ResourceChanges []struct {
			Address, Type, Name string
			Index               any
			Change              struct {
				Actions []string `json:"actions"`
				Before  struct {
					Scope any `json:"scope"`
				} `json:"before"`
			}
		} `json:"resource_changes"`
	}
	if json.Unmarshal(raw, &plan) != nil || plan.FormatVersion == "" {
		return Plan{}, errors.New("reading the plan: tofu show -json did not print a plan")
	}
	p := Plan{}
	for _, c := range plan.ResourceChanges {
		scope, _ := c.Change.Before.Scope.(string)
		p.Changes = append(p.Changes, Change{c.Address, c.Type, c.Name, c.Index, c.Change.Actions, scope})
	}
	return p, nil
}

// ChangesBeyond lists, as "<address> (<actions>)", each change p makes that shown doesn't make the same way.
func (p Plan) ChangesBeyond(shown Plan) []string {
	made := map[string]string{}
	for _, c := range shown.Changes {
		made[c.Address] = strings.Join(c.Actions, ",")
	}
	var beyond []string
	for _, c := range p.Changes {
		actions := strings.Join(c.Actions, ",")
		if actions != "no-op" && actions != "read" && made[c.Address] != actions {
			beyond = append(beyond, c.Address+" ("+actions+")")
		}
	}
	return beyond
}
