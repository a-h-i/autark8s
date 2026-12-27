// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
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

// DeletedVolumes lists the libvirt volumes a plan deletes.
func (p Plan) DeletedVolumes() []DeletedVolume {
	var deleted []DeletedVolume
	for _, c := range p.Changes {
		if c.Type != "libvirt_volume" || !slices.Contains(c.Actions, "delete") {
			continue
		}
		v := describe(c.Address, c.Name, c.Index)
		v.Replaced = slices.Contains(c.Actions, "create")
		deleted = append(deleted, v)
	}
	return deleted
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
	of := func(disk string) string { return diskName(node[1], disk, host[1]) }
	switch resource {
	case "data":
		return DeletedVolume{Name: DataDiskName(node[1], fmt.Sprint(index), host[1])}
	case "system":
		return DeletedVolume{Name: SystemDiskName(node[1], host[1])}
	case "system_controlplane":
		return DeletedVolume{Name: SystemDiskName(node[1], host[1]), ControlPlane: node[1]}
	case "config_iso":
		return DeletedVolume{Name: of("config ISO"), ISO: true}
	}
	return DeletedVolume{Name: address}
}

// SystemDiskName names the system disk of a node on a host, as DeletedVolume does.
func SystemDiskName(node, host string) string { return diskName(node, "system disk", host) }

// DataDiskName names the data disk key of a node on a host, as DeletedVolume does.
func DataDiskName(node, key, host string) string {
	return diskName(node, "data disk `"+key+"`", host)
}

func diskName(node, disk, host string) string { return fmt.Sprintf("%s's %s on %s", node, disk, host) }
