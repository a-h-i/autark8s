// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"errors"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/effects"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/filechange"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

// NoIngest is why no cluster sends anything in a project without an ingest.
const NoIngest = "the project states no ingest: state one with `autark8s observability set`"

// Signals states which signals the cluster sends, once change was made to it in memory. It refuses a cluster that lists Alloy itself,
// one whose own additions to Alloy need what goes, and a project that `autark8s update` has not moved. used is c as it is changed, and
// saved gets what was written.
func Signals(c *model.Cluster, change model.ListChange, used *model.Resolved, saved func(model.Saved)) syncplan.Part {
	return clusterTopology(c, stated{
		title:    "Signals sent by " + c.Name(),
		changes:  append(filechange.Of(used.Root(), c.Files().Changes()), listChange("telemetry.signals", change)),
		messages: signalMessages(c.Name(), change, used.Settings.Ingest),
		refuse:   func() error { return refuseSignals(used) },
	}, saved)
}

func refuseSignals(used *model.Resolved) error {
	root, ingest := used.Root(), used.Settings.Ingest
	if err := entail.CheckTenants(root, ingest); err != nil {
		return err
	}
	alloy, err := entail.AlloyOf(root, used.Cluster, ingest)
	if err != nil {
		return err
	}
	if err := entail.CheckAdditions(root, used.Cluster, ingest, alloy); err != nil {
		return err
	}
	if alloy.ByHand {
		return errors.New("telemetry.signals decides nothing here: " + printable.Text(strings.Join(effects.Alloy(used.Cluster.Name, alloy), " ")))
	}
	return nil
}

func signalMessages(cluster string, change model.ListChange, ingest project.Ingest) []syncplan.Message {
	messages := noChange(cluster, change)
	if len(change.Changed) > 0 && !ingest.Stated() {
		messages = append(messages, syncplan.Message{Text: cluster + " runs no Alloy: " + NoIngest})
	}
	return messages
}
