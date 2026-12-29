// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package completion

import "testing"

func TestTabSkipsTheVMsOfAFileThatSaysAnotherName(t *testing.T) {
	cmd := inProject(t, map[string]string{
		"autark8s.yaml":               "",
		"topology/hosts/atlas.yaml":   "name: atlas\n",
		"topology/clusters/ci.yaml":   "name: ci\nnode_pools: {w: {nodes: {n1: {host: atlas}}}}\n",
		"topology/clusters/prod.yaml": "name: other\nnode_pools: {w: {nodes: {p1: {host: atlas}}}}\n",
		"topology/clusters/Ci.yaml":   "name: Ci\nnode_pools: {w: {nodes: {c1: {host: atlas}}}}\n",
	})
	wantOffers(t, "VMs", cmd, VM, []string{"atlas"}, []string{"ci/n1"})
	wantOffers(t, "clusters", cmd, Names(Cluster), nil, []string{"Ci", "ci", "prod"})
}
