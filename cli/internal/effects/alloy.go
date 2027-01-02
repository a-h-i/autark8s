// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package effects words what the files that follow from the topology do, and what they leave to the operator.
package effects

import (
	"fmt"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

// Alloy is what a person needs to know of the cluster's Alloy, a line each.
func Alloy(cluster string, a entail.Alloy) []string {
	var lines []string
	if a.NoCluster != "" {
		lines = append(lines, NoIngestCluster(a.NoCluster))
	}
	if a.ByHand {
		signals := "list what it sends in telemetry.signals"
		if a.HandSignals != "" {
			signals = "list its signals, `telemetry: {signals: [" + a.HandSignals + "]}`,"
		}
		lines = append(lines, fmt.Sprintf("%s lists Alloy itself in %s: none is derived for it. To let it follow the ingest, take its Alloy entries out, %s in topology/clusters/%s.yaml, and run `autark8s cluster sync %s`", cluster, project.OwnControllers(cluster), signals, cluster, cluster))
	}
	if a.NoSignals {
		lines = append(lines, fmt.Sprintf("%s runs no Alloy: it states no signals. Add what it sends with `autark8s cluster signal add %s metrics logs audit`, or state none in topology/clusters/%s.yaml, as `telemetry: {signals: []}`", cluster, cluster, cluster))
	}
	if a.NoLGTM {
		lines = append(lines, fmt.Sprintf("%s runs no Alloy until it runs LGTM, whose stores it writes to: `autark8s cluster sync %s` says what LGTM waits for, and adds it", cluster, cluster))
	}
	if a.Lacks != "" {
		lines = append(lines, fmt.Sprintf("%s runs no Alloy: it lacks its credential for the ingest, %s. Make it with `autark8s secret new --k8s-secret alloy/alloy-ingest %s username password`, fill it in with `sops edit`, and run `autark8s cluster sync %s`", cluster, a.Lacks, a.Lacks, cluster))
	}
	return lines
}

// NoIngestCluster says that the ingest is a cluster the project does not have.
func NoIngestCluster(cluster string) string {
	return fmt.Sprintf("the ingest is the cluster %s, which the project does not have yet: add it with `autark8s cluster add %s`", cluster, cluster)
}
