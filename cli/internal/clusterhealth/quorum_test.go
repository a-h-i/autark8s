// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clusterhealth

import (
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func TestNoControlPlaneLeavesQuorumUnverified(t *testing.T) {
	q := CheckQuorum(t.Context(), tool.Env{}, "", topology.Cluster{}, nil)
	if q.Lost() || q.HasMajority() || len(q.Problems) != 1 || q.Problems[0].Reason != "no existing control plane to ask for etcd members" {
		t.Fatalf("got %+v", q)
	}
}
