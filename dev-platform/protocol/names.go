// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package protocol

import (
	"fmt"
	"strconv"
	"strings"
)

// InterfacePrefix starts the name of every interface the network daemon makes on the workstation.
const InterfacePrefix = "a8s"

// The names of the interfaces inside a namespace's network namespace.
const (
	// InsideLink is the inside end of its link to the workstation.
	InsideLink = "workstation"
	// InsideInternet is the way to the internet that pasta makes.
	InsideInternet = "internet"
	// InsideBridge is the bridge its servers' taps are ports of.
	InsideBridge = "br0"
)

// LinkName is the name of a link's end on the workstation.
func LinkName(number int) string { return InterfacePrefix + strconv.Itoa(number) }

// IsLinkName says whether LinkName gives a name.
func IsLinkName(name string) bool {
	number, err := strconv.Atoi(strings.TrimPrefix(name, InterfacePrefix))
	return err == nil && number >= 0 && LinkName(number) == name
}

// TapName is the name of a host's tap inside its namespace's network namespace.
func TapName(host int) string { return InsideBridge + "-h" + strconv.Itoa(host) }

// VLANName is the name of a vSwitch's VLAN interface inside its namespace's network namespace.
func VLANName(vlan int) string { return InsideBridge + "." + strconv.Itoa(vlan) }

// LinkOwner is what marks a link as the network daemon's: the user and the namespace it is for, and the inode of the
// network namespace its other end was put in.
type LinkOwner struct {
	UID       uint32
	Namespace string
	NetNS     uint64
}

const linkAliasFormat = "autark8s-dev link uid=%d namespace=%s netns=%d"

// Alias is the alias of the link's end on the workstation.
func (o LinkOwner) Alias() string { return fmt.Sprintf(linkAliasFormat, o.UID, o.Namespace, o.NetNS) }

// ParseLinkAlias reads the owner an alias names, and whether the alias is one Alias gives.
func ParseLinkAlias(alias string) (LinkOwner, bool) {
	var o LinkOwner
	if _, err := fmt.Sscanf(alias, linkAliasFormat, &o.UID, &o.Namespace, &o.NetNS); err != nil {
		return LinkOwner{}, false
	}
	return o, o.Alias() == alias && !strings.ContainsAny(alias, "\n")
}

func formatUID(uid uint32) string { return strconv.FormatUint(uint64(uid), 10) }
