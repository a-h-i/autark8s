// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
)

// Plan is a saved plan, read once into its resource changes.
type Plan struct {
	Changes []Change
	// Outputs are the names of the root's outputs that change.
	Outputs []string
}

// Change is one resource change, with its scope before the change when it had one.
type Change struct {
	Address, Type, Name string
	Index               any
	Actions             []string
	// Scope is a role assignment's scope; the rest of a resource's values, secrets among them, is not kept.
	Scope string
	// ConfigUnknown is whether a talos_machine's machine_configuration_hash is not known before the apply.
	ConfigUnknown bool
	// Mode is "managed", or "data" and the like for what is only read; "" is managed.
	Mode string
	// PreviousAddress is the address that a moved resource had.
	PreviousAddress string
	// Imported is whether the plan takes an existing resource into the state.
	Imported bool
	// Deposed is the key of an object left over from an earlier replacement, which the change is of.
	Deposed string
	// NewImage is whether a talos_machine gets another Talos image, and Image that image, "" where it is not known yet.
	NewImage bool
	Image    string
	// Starts is whether a VM that does not run is started.
	Starts bool
	// SameKubernetes is whether a talos_cluster is known to keep its Kubernetes version; its provider upgrades the cluster to another.
	SameKubernetes bool
}

// ReadPlan reads the plan saved in file into its resource changes. The plan's JSON holds secrets: no error repeats it.
func (r Root) ReadPlan(ctx context.Context, file string) (Plan, error) {
	raw, err := r.env.Output(ctx, nil, "tofu", r.args("show", "-no-color", "-json", file)...)
	if err != nil {
		return Plan{}, fmt.Errorf("reading the plan: %w", err)
	}
	var plan struct {
		FormatVersion   string `json:"format_version"`
		ResourceChanges []struct {
			Address, Type, Name, Mode, Deposed string
			PreviousAddress                    string `json:"previous_address"`
			Index                              any
			Change                             struct {
				Actions      []string        `json:"actions"`
				Importing    json.RawMessage `json:"importing"`
				AfterUnknown struct {
					Hash any `json:"machine_configuration_hash"`
				} `json:"after_unknown"`
				Before struct {
					Scope      any `json:"scope"`
					Image      any `json:"image"`
					Running    any `json:"running"`
					Kubernetes any `json:"kubernetes_version"`
				} `json:"before"`
				After struct {
					Image      any `json:"image"`
					Running    any `json:"running"`
					Kubernetes any `json:"kubernetes_version"`
				} `json:"after"`
			}
		} `json:"resource_changes"`
		OutputChanges map[string]struct {
			Actions []string `json:"actions"`
		} `json:"output_changes"`
	}
	if json.Unmarshal(raw, &plan) != nil || plan.FormatVersion == "" {
		return Plan{}, errors.New("reading the plan: tofu show -json did not print a plan")
	}
	p := Plan{}
	for _, c := range plan.ResourceChanges {
		scope, _ := c.Change.Before.Scope.(string)
		unknown, _ := c.Change.AfterUnknown.Hash.(bool)
		change := Change{Address: c.Address, Type: c.Type, Name: c.Name, Index: c.Index, Actions: c.Change.Actions, Scope: scope, ConfigUnknown: unknown,
			Mode: c.Mode, PreviousAddress: c.PreviousAddress, Imported: len(c.Change.Importing) > 0, Deposed: c.Deposed}
		switch c.Type {
		case "libvirt_domain":
			change.Starts = c.Change.Before.Running == false && c.Change.After.Running == true
		case "talos_cluster":
			change.SameKubernetes = c.Change.After.Kubernetes == c.Change.Before.Kubernetes && c.Change.After.Kubernetes != nil
		case "talos_machine":
			had, _ := c.Change.Before.Image.(string)
			change.Image, _ = c.Change.After.Image.(string)
			change.NewImage = had != change.Image
		}
		p.Changes = append(p.Changes, change)
	}
	for _, name := range slices.Sorted(maps.Keys(plan.OutputChanges)) {
		if !slices.Equal(plan.OutputChanges[name].Actions, []string{"no-op"}) {
			p.Outputs = append(p.Outputs, name)
		}
	}
	return p, nil
}
