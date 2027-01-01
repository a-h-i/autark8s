// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import "testing"

func TestAWholeNumberOfVCPUsIsCountedInEitherSpelling(t *testing.T) {
	for _, spelling := range []string{"99", "99.0"} {
		c, err := ParseCluster("topology/clusters/ci.yaml", []byte("name: ci\nnode_pools: { p: { role: worker, nodes: { w: { vcpu: "+spelling+" } } } }\n"))
		if err != nil || len(c.Nodes) != 1 || c.Nodes[0].VCPUs != 99 {
			t.Errorf("%s: %v, %+v", spelling, err, c.Nodes)
		}
	}
}
