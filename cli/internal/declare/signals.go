// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Signals states which signals the cluster sends, once change was made to it in memory. It refuses a cluster that lists Alloy itself,
// and one whose own additions to Alloy need what goes. saved gets what was written.
func Signals(root string, c *model.Cluster, change model.SignalChange, ingest project.Ingest, saved func(model.Saved)) syncplan.Part {
	return clusterTopology(c, stated{
		title:  "Topology: what " + c.Name() + " sends, in " + filepath.ToSlash(topology.ClusterFile("", c.Name())),
		lines:  []string{listed(change.Was) + " -> " + listed(change.Is)},
		refuse: func() error { return refuseSignals(root, c, ingest) },
	}, saved)
}

func refuseSignals(root string, c *model.Cluster, ingest project.Ingest) error {
	states, err := c.Read("telemetry")
	if err != nil {
		return err
	}
	alloy, err := entail.AlloyOf(root, states, ingest)
	if err != nil {
		return err
	}
	if alloy.ByHand {
		return errors.New("telemetry.signals decides nothing here: " + printable.Text(strings.Join(report.Alloy(c.Name(), alloy), " ")))
	}
	return entail.CheckAdditions(root, states, ingest, alloy)
}

// listed is the signals for a person.
func listed(signals []string) string {
	if len(signals) == 0 {
		return "none"
	}
	return strings.Join(signals, ", ")
}
