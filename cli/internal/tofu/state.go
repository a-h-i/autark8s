// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"encoding/json"
	"errors"
	"strconv"
)

// stateResource is a resource or data source of a state. The address of a data source lacks its "data.".
type stateResource struct {
	address string
	managed bool
	// instances are the addresses of its instances.
	instances []string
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
		address := res.Type + "." + res.Name
		if res.Module != "" {
			address = res.Module + "." + address
		}
		parsed := stateResource{address: address, managed: res.Mode == "managed"}
		for _, i := range res.Instances {
			parsed.instances = append(parsed.instances, address+indexSuffix(i.IndexKey))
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
