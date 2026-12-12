// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package protocol

import (
	"fmt"
	"strconv"
	"strings"
)

// networkAliasPrefix starts the alias that marks a bridge as the network daemon's, followed by its owner's uid.
const networkAliasPrefix = "autark8s-dev network uid="

// BridgeName is the name of a network's bridge.
func BridgeName(network int) string { return fmt.Sprintf("a8s%d", network) }

// TapName is the name of a host's tap on a network's bridge.
func TapName(network, host int) string { return fmt.Sprintf("a8s%d-h%d", network, host) }

// VLANName is the name of a vSwitch's VLAN interface on a network's bridge.
func VLANName(network, vlan int) string { return fmt.Sprintf("a8s%d.%d", network, vlan) }

// NetworkAlias is the alias of a bridge the network daemon made for uid.
func NetworkAlias(uid uint32) string {
	return networkAliasPrefix + strconv.FormatUint(uint64(uid), 10)
}

// NetworkOwner reads the uid a bridge's alias names, and whether the alias is one NetworkAlias gives.
func NetworkOwner(alias string) (uint32, bool) {
	digits, marked := strings.CutPrefix(alias, networkAliasPrefix)
	uid, err := strconv.ParseUint(digits, 10, 32)
	return uint32(uid), marked && err == nil && strconv.FormatUint(uid, 10) == digits
}
