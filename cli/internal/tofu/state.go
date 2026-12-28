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
	"strconv"
)

// stateInstance is one instance in the state, carrying only its address.
type stateInstance struct {
	Address string
}

// stateResource is a resource or data source of a state.
type stateResource struct {
	address   string
	managed   bool
	instances []stateInstance
}

// parseState lists what a pulled state holds; an empty one holds nothing.
func parseState(raw []byte) ([]stateResource, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var state struct {
		Version   int `json:"version"`
		Resources []struct {
			Module, Mode, Type, Name string
			Instances                []struct {
				IndexKey any `json:"index_key"`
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
		parsed := stateResource{address: address, managed: managed}
		for _, i := range res.Instances {
			parsed.instances = append(parsed.instances, stateInstance{Address: address + indexSuffix(i.IndexKey)})
		}
		all = append(all, parsed)
	}
	return all, nil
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
