// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// Plan is a saved plan, read once into its resource changes.
type Plan struct {
	Changes []Change
}

// Change is one resource change, with its state before the change.
type Change struct {
	Address, Type, Name string
	Index               any
	Actions             []string
	Before              map[string]any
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
				Actions []string       `json:"actions"`
				Before  map[string]any `json:"before"`
			}
		} `json:"resource_changes"`
	}
	if json.Unmarshal(raw, &plan) != nil || plan.FormatVersion == "" {
		return Plan{}, errors.New("reading the plan: tofu show -json did not print a plan")
	}
	p := Plan{}
	for _, c := range plan.ResourceChanges {
		p.Changes = append(p.Changes, Change{c.Address, c.Type, c.Name, c.Index, c.Change.Actions, c.Change.Before})
	}
	return p, nil
}

// Forgets returns the addresses a plan forgets.
func (p Plan) Forgets() []string {
	var forgets []string
	for _, c := range p.Changes {
		if slices.Contains(c.Actions, "forget") {
			forgets = append(forgets, c.Address)
		}
	}
	return forgets
}
