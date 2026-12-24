// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Held is a resource or data source the state holds: its address, and each instance with its provider ID.
type Held struct {
	Address   string
	Instances []Instance
}

// Instance is one instance in the state, with the ID tofu import takes to bring it back; a data source's has none.
type Instance struct {
	Address, ID string
}

// InState is what the state holds that matters to taking a cluster off its dns.tf.
type InState struct {
	// Held are dns.tf's resources and data sources the state holds.
	Held []Held
	// Unmoved are dns.tf's moves whose from the state still holds: OpenTofu plans nothing that leaves out half of a move.
	Unmoved []Move
	// others are what the state holds beside Held.
	others []stateResource
}

// InState reads the state with tofu state pull, which needs no provider. The state holds secrets: only addresses, IDs
// and providers leave this function, and no error repeats it.
func (f DNSFile) InState(ctx context.Context, r Root) (InState, error) {
	raw, err := r.env.Output(ctx, nil, "tofu", r.args("state", "pull")...)
	if err != nil {
		return InState{}, fmt.Errorf("reading the state: %w", err)
	}
	all, err := parseState(raw)
	if err != nil {
		return InState{}, err
	}
	addresses := slices.Concat(f.Resources, f.Data)
	in := InState{Held: held(all, addresses)}
	for _, res := range all {
		if !slices.Contains(addresses, res.address) {
			in.others = append(in.others, res)
		}
	}
	for _, m := range f.Moved {
		if slices.ContainsFunc(all, func(res stateResource) bool { return res.address == m.From }) {
			in.Unmoved = append(in.Unmoved, m)
		}
	}
	return in, nil
}

// user is the address of something beside dns.tf's that the state holds of a hashicorp provider, or "".
func (in InState) user(provider string) string {
	for _, res := range in.others {
		if slices.ContainsFunc(res.providers, func(p string) bool { return strings.Contains(p, "/hashicorp/"+provider+`"]`) }) {
			return res.address
		}
	}
	return ""
}

// stateResource is a resource or data source of a state, with the addresses of its provider configurations: the state names
// one per instance when the configuration has for_each.
type stateResource struct {
	address   string
	providers []string
	instances []Instance
}

// parseState lists what a pulled state holds; an empty one holds nothing.
func parseState(raw []byte) ([]stateResource, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var state struct {
		Version   int `json:"version"`
		Resources []struct {
			Module, Mode, Type, Name, Provider string
			Instances                          []struct {
				IndexKey   any             `json:"index_key"`
				Provider   string          `json:"provider"`
				Attributes json.RawMessage `json:"attributes"`
			} `json:"instances"`
		} `json:"resources"`
	}
	if json.Unmarshal(raw, &state) != nil || state.Version == 0 {
		return nil, errors.New("reading the state: tofu state pull did not print a state")
	}
	var all []stateResource
	for _, res := range state.Resources {
		address, managed := res.Type+"."+res.Name, res.Mode == "managed"
		if !managed {
			address = res.Mode + "." + address
		}
		if res.Module != "" {
			address = res.Module + "." + address
		}
		parsed := stateResource{address: address, providers: []string{res.Provider}}
		for _, i := range res.Instances {
			instance := Instance{Address: address + indexSuffix(i.IndexKey)}
			if managed {
				instance.ID = instanceID(i.Attributes)
			}
			parsed.instances = append(parsed.instances, instance)
			parsed.providers = append(parsed.providers, i.Provider)
		}
		all = append(all, parsed)
	}
	return all, nil
}

// held picks the addresses out of what the state holds, in the addresses' order.
func held(all []stateResource, addresses []string) []Held {
	var out []Held
	for _, address := range addresses {
		h := Held{Address: address}
		found := false
		for _, res := range all {
			if res.address == address {
				found = true
				h.Instances = append(h.Instances, res.instances...)
			}
		}
		if found {
			out = append(out, h)
		}
	}
	return out
}

// instanceID is an instance's id attribute, as its JSON writes it when it is not a string, or "" when it has none.
func instanceID(attributes json.RawMessage) string {
	var attrs struct {
		ID json.RawMessage `json:"id"`
	}
	if json.Unmarshal(attributes, &attrs) != nil || len(attrs.ID) == 0 || string(attrs.ID) == "null" {
		return ""
	}
	var id string
	if json.Unmarshal(attrs.ID, &id) != nil {
		return string(attrs.ID)
	}
	return id
}

// indexSuffix is an instance's key as its address writes it.
func indexSuffix(key any) string {
	switch k := key.(type) {
	case string:
		return "[" + strconv.Quote(k) + "]"
	case float64:
		return "[" + strconv.FormatFloat(k, 'f', -1, 64) + "]"
	}
	return ""
}

// ErrLocked is a command's error when another holds the state's lock.
var ErrLocked = errors.New("the state is locked")

// StateRemove removes the resources and data sources at addresses, with all their instances, from the state; nothing is deleted at a
// provider.
func (r Root) StateRemove(ctx context.Context, addresses []string) error {
	if len(addresses) == 0 {
		return nil
	}
	out, err := r.Command(ctx, append([]string{"state", "rm", "-no-color"}, addresses...)...).CombinedOutput()
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case bytes.Contains(out, []byte("Error acquiring the state lock")):
		return fmt.Errorf("tofu state rm: %w: %w\n%s", ErrLocked, err, out)
	}
	return fmt.Errorf("tofu state rm: %w\n%s", err, out)
}
