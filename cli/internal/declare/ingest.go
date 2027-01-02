// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"fmt"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/effects"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/filechange"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// IngestUse is what in the project the ingest concerns.
type IngestUse struct {
	Root string
	// Ingest is the ingest as it is changed.
	Ingest project.Ingest
	// Issuer is the default certificate issuer that the topology file of the ingest's cluster states, or "".
	Issuer string
	// Clusters are the clusters that a sync can take, by name.
	Clusters []topology.Cluster
	// Hosts are the names of the hosts.
	Hosts []string
}

func (u IngestUse) has(cluster string) bool {
	return slices.ContainsFunc(u.Clusters, func(c topology.Cluster) bool { return c.Name == cluster })
}

// Ingest states where the project's telemetry goes, once change was made to the settings in memory. It refuses an ingest that leaves a
// cluster without what it needs. saved gets what was written.
func Ingest(settings *model.Settings, change model.IngestChange, use IngestUse, resent model.Resent, saved func(model.Saved)) syncplan.Part {
	return projectFile(settings, stated{
		title:    "Telemetry ingest",
		changes:  append(filechange.Of(use.Root, settings.Changes()), ingestSetting(change.From, use.Ingest)),
		messages: ingestMessages(settings.Dirty(), change, use, resent),
		refuse:   func() error { return entail.CheckIngest(use.Root, use.Clusters, use.Ingest) },
	}, saved)
}

func ingestSetting(was, is project.Ingest) output.Change {
	var fields settingFields
	fields.add("cluster", optional(was.Cluster), optional(is.Cluster))
	fields.add("url", optional(was.URL), optional(is.URL))
	return output.Change{Action: output.Update, Kind: output.Setting, Name: "observability.ingest", Fields: fields}
}

func ingestMessages(changed bool, change model.IngestChange, use IngestUse, resent model.Resent) []syncplan.Message {
	if !changed {
		return []syncplan.Message{{Text: project.File + " states this already: telemetry goes to " + describeIngest(use.Ingest, change.Is)}}
	}
	if !use.Ingest.Stated() {
		text := "All sending will stop: a cluster's with its sync"
		if len(use.Hosts) > 0 {
			text += ", while the hosts go on sending until `autark8s host configure`"
		}
		return []syncplan.Message{{Text: text, Warning: true}}
	}
	var messages []syncplan.Message
	if change.Was != change.Is {
		text := "telemetry goes to " + change.Is
		if change.Was != "" {
			text += ", in place of " + change.Was
		}
		messages = append(messages, syncplan.Message{Text: text})
	}
	if line := effects.Resent(resent); line != "" {
		messages = append(messages, syncplan.Message{Text: line, Warning: true})
	}
	if use.Ingest.Cluster != change.From.Cluster && use.Issuer == project.ReservedIssuer {
		messages = append(messages, syncplan.Message{Text: effects.SelfSignedIngest(use.Ingest.Cluster, true), Warning: true})
	}
	return messages
}

// describeIngest is the ingest for a person: its address and its cluster.
func describeIngest(i project.Ingest, address string) string {
	name := printable.Text(i.Cluster)
	switch {
	case !i.Stated():
		return "nowhere"
	case i.Cluster == "":
		return address + ", outside the project"
	case address == "":
		return "the cluster " + name
	}
	return printable.Text(address) + ", the cluster " + name
}

// IngestNext says what to do once the ingest is stated in place of from: what sends nothing, what is left by hand, and the steps in
// their order.
func IngestNext(from project.Ingest, use IngestUse) ([]output.Part, error) {
	var said []output.Part
	if use.Ingest.Stated() {
		left, err := leftByIngest(use)
		if err != nil {
			return nil, err
		}
		for _, line := range left {
			said = append(said, output.Message{Text: line})
		}
	}
	syncs, err := ingestSyncs(from, use)
	if err != nil {
		return nil, err
	}
	next := Next(syncs...)
	own := use.Ingest.Cluster
	if own != "" && !use.has(own) {
		next = slices.Insert(next, 0, output.Instruction{Command: "autark8s cluster add " + own})
	}
	if len(use.Hosts) > 0 {
		configure := output.Instruction{Command: "autark8s host configure " + strings.Join(use.Hosts, " ")}
		if own != "" {
			configure.Condition = "once Flux has applied it"
		}
		next = append(next, configure)
	}
	return append(said, next), nil
}

// ingestSyncs are the clusters whose syncs carry the ingest out, each once: the ingest's own, then the others that send. Where there is
// none of these it is one cluster, whose sync writes the address that all share.
func ingestSyncs(from project.Ingest, use IngestUse) ([]string, error) {
	var syncs []string
	if use.has(use.Ingest.Cluster) {
		syncs = append(syncs, use.Ingest.Cluster)
	}
	for _, c := range use.Clusters {
		signals, err := c.Signals()
		if err != nil {
			return nil, err
		}
		if len(signals) > 0 && c.Name != use.Ingest.Cluster {
			syncs = append(syncs, c.Name)
		}
	}
	switch {
	case len(syncs) > 0 || len(use.Clusters) == 0:
		return syncs, nil
	case use.has(from.Cluster):
		return []string{from.Cluster}, nil
	}
	return []string{use.Clusters[0].Name}, nil
}

// leftByIngest names the clusters that state no signals, those that run LGTM and are not the ingest, and the password that the hosts
// lack for an ingest outside the project.
func leftByIngest(use IngestUse) ([]string, error) {
	var left []string
	for _, c := range use.Clusters {
		alloy, err := entail.AlloyOf(use.Root, c, use.Ingest)
		if err != nil {
			return nil, err
		}
		if alloy.NoSignals {
			left = append(left, fmt.Sprintf("%s states no signals and sends nothing: autark8s cluster signal add %s <signal>", c.Name, c.Name))
		}
		lgtm, err := project.RunsLGTM(use.Root, c.Name)
		if err != nil {
			return nil, err
		}
		if lgtm && c.Name != use.Ingest.Cluster {
			left = append(left, fmt.Sprintf("%s still runs LGTM, under the new address, and is not the ingest: take lgtm out of kubernetes/%s/apps/kustomization.yaml when you no longer need it", c.Name, c.Name))
		}
	}
	if use.Ingest.Cluster == "" && len(use.Hosts) > 0 {
		password, err := project.MissingHostsPassword(use.Root)
		if err != nil {
			return nil, err
		}
		if password != "" {
			left = append(left, password)
		}
	}
	return left, nil
}
