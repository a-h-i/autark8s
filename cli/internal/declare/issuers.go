// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"cmp"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/effects"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

// Issuers states which certificate issuers the cluster runs, once change was made to it in memory. It refuses a cluster that lists an
// issuer which the project does not have. used is c as it is changed, and saved gets what was written.
func Issuers(c *model.Cluster, change model.IssuerChange, used *model.Resolved, saved func(model.Saved)) syncplan.Part {
	lines := []string{Listed(change.Was) + " -> " + Listed(change.Is)}
	if change.StatedWas != change.StatedIs {
		lines = append(lines, "default_issuer: "+statedDefault(change))
	}
	return clusterTopology(c, stated{
		title:    "Topology: which certificate issuers " + c.Name() + " runs, in " + clusterFile(c.Name()),
		lines:    lines,
		messages: append(listMessages(c.Name(), change), selfSignedIngest(change, used)...),
		refuse:   func() error { return entail.CheckIssuers(used.Cluster, used.Settings.Certificates) },
	}, saved)
}

// DefaultIssuer states the certificate issuer of the cluster's apps, as Issuers does for the list.
func DefaultIssuer(c *model.Cluster, change model.IssuerChange, used *model.Resolved, saved func(model.Saved)) syncplan.Part {
	var messages []syncplan.Message
	if change.StatedWas == change.StatedIs {
		messages = append(messages, syncplan.Message{Text: change.StatedIs + " is the default issuer of " + c.Name() + " already"})
	}
	if !slices.Contains(change.Is, change.StatedIs) {
		messages = append(messages, syncplan.Message{Text: unlisted(c.Name(), change.StatedIs, used)})
	}
	return clusterTopology(c, stated{
		title:    "Topology: the default certificate issuer of " + c.Name() + ", in " + clusterFile(c.Name()),
		lines:    []string{statedDefault(change)},
		messages: append(messages, selfSignedIngest(change, used)...),
		refuse:   func() error { return entail.CheckIssuers(used.Cluster, used.Settings.Certificates) },
	}, saved)
}

// unlisted says where a default that the cluster does not list has to come from.
func unlisted(cluster, issuer string, used *model.Resolved) string {
	from := "it has to be a ClusterIssuer of your own"
	if used.Settings.Certificates.CheckIssuer(issuer) == nil {
		from = "add it with `autark8s cluster issuer add " + cluster + " " + issuer + "`, or run a ClusterIssuer of your own with that name"
	}
	return cluster + " does not list " + issuer + ": " + from + ". `autark8s check` looks for it"
}

func statedDefault(change model.IssuerChange) string {
	return cmp.Or(change.StatedWas, "none") + " -> " + cmp.Or(change.StatedIs, "none")
}

// listMessages says what a change of the list does to the default.
func listMessages(cluster string, change model.IssuerChange) []syncplan.Message {
	messages := noChange(cluster, change.ListChange)
	text := ""
	switch {
	case change.StatedWas == "" && change.StatedIs != "":
		text = change.StatedIs + " stays the default issuer of " + cluster + ": certificates.default_issuer states it now"
	case change.StatedWas != "" && change.StatedIs == "" && change.DefaultIs != "":
		text = "certificates.default_issuer named " + change.StatedWas + " and goes: " + change.DefaultIs + " is the only issuer of " + cluster + ", and so the default"
	case change.StatedWas != "" && change.StatedIs == "":
		text = "certificates.default_issuer named " + change.StatedWas + " and goes: " + cluster + " has no default issuer"
	case len(change.Changed) > 0 && len(change.Is) > 1 && change.DefaultIs == "":
		text = cluster + " lists several issuers and states no default, which apps that use `${CLUSTER_ISSUER}` need: choose one with `autark8s cluster issuer default " + cluster + " <issuer>`"
	default:
		return messages
	}
	return append(messages, syncplan.Message{Text: text})
}

func selfSignedIngest(change model.IssuerChange, used *model.Resolved) []syncplan.Message {
	if !entail.SelfSignsIngest(used.Cluster.Name, used.Settings.Ingest, change.DefaultWas, change.DefaultIs) {
		return nil
	}
	return []syncplan.Message{{Text: effects.SelfSignedIngest(used.Cluster.Name), Warning: true}}
}
