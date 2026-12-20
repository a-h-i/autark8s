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
)

// Held is a resource the state holds: its address, and each instance with its provider ID.
type Held struct {
	Address   string
	Instances []Instance
}

// Instance is one instance of a resource in the state, with the ID tofu import takes to bring it back.
type Instance struct {
	Address, ID string
}

// Held returns, of addresses, those the state holds, in their order, read with tofu state pull, which needs no
// provider. The state holds secrets: only the addresses and IDs leave this function, and no error repeats it.
func (r Root) Held(ctx context.Context, addresses []string) ([]Held, error) {
	raw, err := r.env.Output(ctx, nil, "tofu", r.args("state", "pull")...)
	if err != nil {
		return nil, fmt.Errorf("reading the state: %w", err)
	}
	return held(raw, addresses)
}

// Held returns which of f's resources the state holds, with their IDs, and each move of f whose from the state still
// holds: OpenTofu plans nothing that leaves out half of a move.
func (f DNSFile) Held(ctx context.Context, r Root) (held []Held, unmoved []Move, err error) {
	addresses := slices.Clone(f.Resources)
	for _, m := range f.Moved {
		addresses = append(addresses, m.From)
	}
	all, err := r.Held(ctx, addresses)
	if err != nil {
		return nil, nil, err
	}
	for _, h := range all {
		if slices.Contains(f.Resources, h.Address) {
			held = append(held, h)
		}
	}
	for _, m := range f.Moved {
		if slices.ContainsFunc(all, func(h Held) bool { return h.Address == m.From }) {
			unmoved = append(unmoved, m)
		}
	}
	return held, unmoved, nil
}

// held picks the addresses' resources out of a pulled state.
func held(raw []byte, addresses []string) ([]Held, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var state struct {
		Version   int `json:"version"`
		Resources []struct {
			Module, Mode, Type, Name string
			Instances                []struct {
				IndexKey   any             `json:"index_key"`
				Attributes json.RawMessage `json:"attributes"`
			} `json:"instances"`
		} `json:"resources"`
	}
	if json.Unmarshal(raw, &state) != nil || state.Version == 0 {
		return nil, errors.New("reading the state: tofu state pull did not print a state")
	}
	byAddress := map[string]*Held{}
	for _, res := range state.Resources {
		if res.Mode != "managed" {
			continue
		}
		address := res.Type + "." + res.Name
		if res.Module != "" {
			address = res.Module + "." + address
		}
		if !slices.Contains(addresses, address) {
			continue
		}
		h := byAddress[address]
		if h == nil {
			h = &Held{Address: address}
			byAddress[address] = h
		}
		for _, i := range res.Instances {
			h.Instances = append(h.Instances, Instance{address + indexSuffix(i.IndexKey), instanceID(i.Attributes)})
		}
	}
	var out []Held
	for _, address := range addresses {
		if h := byAddress[address]; h != nil {
			out = append(out, *h)
			delete(byAddress, address)
		}
	}
	return out, nil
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

// StateRemove removes the resources at addresses, with all their instances, from the state; nothing is deleted at a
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
