// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"fmt"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/filechange"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// NoLGTM is why no stated period does anything in a project without an LGTM.
const NoLGTM = "no cluster of this project runs LGTM: these periods have no effect yet"

// RetentionSync is the cluster whose sync writes the periods of every LGTM of the project: the ingest's where it can be synced, or else
// one that runs LGTM. It is empty where none does.
func RetentionSync(p *model.Project, root string, ingest project.Ingest) (string, error) {
	stacks, _, err := entail.LGTMStacks(root)
	if err != nil || len(stacks) == 0 {
		return "", err
	}
	clusters, err := p.OnFlux()
	if err != nil {
		return "", err
	}
	if slices.Contains(clusters, ingest.Cluster) {
		return ingest.Cluster, nil
	}
	return stacks[0], nil
}

// Retention states how long the scope's signals are kept, once change was made in memory. It refuses periods that a sync would refuse.
// sync is what RetentionSync gives, and saved gets what was written.
func Retention(root, scope string, change model.RetentionChange, ingest project.Ingest, sync string, saved func(model.Saved)) syncplan.Part {
	s := stated{
		title:    "Retention for " + scope,
		messages: retentionMessages(scope, change, sync),
		refuse: func() error {
			periods, err := entail.ReadPeriods(root)
			if err != nil {
				return err
			}
			return entail.CheckPeriods(root, periods.Stating(scope, change.Is), ingest)
		},
	}
	periods := output.Change{Action: output.Update, Kind: output.Setting, Name: "observability.retention." + scope, Fields: changedPeriods(change)}
	if change.Cluster != nil {
		periods.Name = "telemetry.retention"
		s.changes = append(filechange.Of(root, change.Cluster.Files().Changes()), periods)
		return clusterTopology(change.Cluster, s, saved)
	}
	s.changes = append(filechange.Of(root, change.Settings.Changes()), periods)
	return projectFile(change.Settings, s, saved)
}

func retentionMessages(scope string, change model.RetentionChange, sync string) []syncplan.Message {
	var messages []syncplan.Message
	if same := change.NoChange; len(same) > 0 {
		text := fmt.Sprintf("%s: states no period for %s", scope, strings.Join(same, ", "))
		if change.Is[same[0]] != "" {
			text = fmt.Sprintf("%s: states this period for %s already", scope, strings.Join(same, ", "))
		}
		messages = append(messages, syncplan.Message{Text: text})
	}
	if len(change.Changed) > 0 && sync == "" {
		messages = append(messages, syncplan.Message{Text: NoLGTM})
	}
	return messages
}

// RetentionNext says what to do once periods are stated. sync is what RetentionSync gives.
func RetentionNext(sync string) output.Next {
	if sync == "" {
		return output.Next{{Action: "commit and push"}}
	}
	return Next(sync)
}

func changedPeriods(change model.RetentionChange) []output.Field {
	var fields settingFields
	for _, signal := range topology.SignalNames() {
		fields.add(signal, optional(change.Was[signal]), optional(change.Is[signal]))
	}
	return fields
}
