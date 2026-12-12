// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package protocol

import "testing"

func TestNetworkOwnerReadsTheUIDOfANetworkAlias(t *testing.T) {
	for _, uid := range []uint32{0, 1000, 4294967295} {
		if got, marked := NetworkOwner(NetworkAlias(uid)); !marked || got != uid {
			t.Errorf("NetworkOwner(NetworkAlias(%d)) = %d, %v", uid, got, marked)
		}
	}
	for _, alias := range []string{"", "autark8s-dev network uid=", "autark8s-dev network uid=01000", "autark8s-dev network uid=+1000",
		"autark8s-dev network uid=4294967296", "autark8s-dev uplink uid=1000", "autark8s-dev network uid=1000 "} {
		if _, marked := NetworkOwner(alias); marked {
			t.Errorf("NetworkOwner(%q) is marked", alias)
		}
	}
}
