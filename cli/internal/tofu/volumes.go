// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
)

// DeletedVolume is a libvirt volume that a plan deletes.
type DeletedVolume struct {
	// Name says which volume it is: its node, its disk and its host.
	Name string
	// Replaced is whether the plan makes a new volume in its place.
	Replaced bool
	// ISO is whether it is an installation or config image, which the platform makes again.
	ISO bool
	// ControlPlane is the node whose etcd member the volume holds, or "".
	ControlPlane string
}

// DeletedVolumes reads the plan saved in file. The plan's JSON holds secrets: no error repeats it.
func (r Root) DeletedVolumes(ctx context.Context, file string) ([]DeletedVolume, error) {
	raw, err := r.env.Output(ctx, nil, "tofu", r.args("show", "-json", file)...)
	if err != nil {
		return nil, fmt.Errorf("reading the plan: %w", err)
	}
	var plan struct {
		FormatVersion   string `json:"format_version"`
		ResourceChanges []struct {
			Address, Type, Name string
			Index               any
			Change              struct{ Actions []string }
		} `json:"resource_changes"`
	}
	if json.Unmarshal(raw, &plan) != nil || plan.FormatVersion == "" {
		return nil, errors.New("reading the plan: tofu show -json did not print a plan")
	}
	var deleted []DeletedVolume
	for _, c := range plan.ResourceChanges {
		if c.Type != "libvirt_volume" || !slices.Contains(c.Change.Actions, "delete") {
			continue
		}
		v := describe(c.Address, c.Name, c.Index)
		v.Replaced = slices.Contains(c.Change.Actions, "create")
		deleted = append(deleted, v)
	}
	return deleted, nil
}

var (
	hostKey = regexp.MustCompile(`module\.host\["([^"]+)"\]`)
	nodeKey = regexp.MustCompile(`module\.vm\["([^"]+)"\]`)
)

// describe names a volume of the cluster-host and talos-vm modules; any other keeps its address as its name.
func describe(address, resource string, index any) DeletedVolume {
	host, node := hostKey.FindStringSubmatch(address), nodeKey.FindStringSubmatch(address)
	if host == nil {
		return DeletedVolume{Name: address}
	}
	if node == nil {
		if resource == "talos_iso" {
			return DeletedVolume{Name: host[1] + "'s Talos ISO", ISO: true}
		}
		return DeletedVolume{Name: address}
	}
	of := func(disk string) string { return fmt.Sprintf("%s's %s on %s", node[1], disk, host[1]) }
	switch resource {
	case "data":
		return DeletedVolume{Name: of(fmt.Sprintf("data disk `%v`", index))}
	case "system":
		return DeletedVolume{Name: of("system disk")}
	case "system_controlplane":
		return DeletedVolume{Name: of("system disk"), ControlPlane: node[1]}
	case "config_iso":
		return DeletedVolume{Name: of("config ISO"), ISO: true}
	}
	return DeletedVolume{Name: address}
}
