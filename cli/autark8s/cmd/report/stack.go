// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package report

import (
	"fmt"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/entail"
)

// Stack says what the LGTM of the ingest's cluster waits for, a line for each thing that names it first, or that the plan lists it.
func Stack(s entail.Stack, t entail.Tenants) []string {
	switch {
	case s.Cluster == "":
		return nil
	case s.Listed:
		return append([]string{fmt.Sprintf("this adds LGTM to %s: Flux brings it up once you push", s.Cluster)}, slackNote(t)...)
	}
	lines := []string{fmt.Sprintf("%s does not run LGTM yet. Once nothing below is missing, `autark8s cluster sync %s` adds it:", s.Cluster, s.Cluster)}
	for _, other := range s.Others {
		lines = append(lines, fmt.Sprintf("  %s still lists an LGTM, and a project runs one at a time: take `lgtm`, or your folder that takes it in, out of kubernetes/%s/apps/kustomization.yaml", other, other))
	}
	for _, m := range s.Missing {
		lines = append(lines, "  "+missing(s.Cluster, m))
	}
	if s.SignIn != "" {
		lines = append(lines, fmt.Sprintf("  %s has the starter's sign-in provider: put in yours, with Grafana's client ID and endpoints at it. LGTM does not wait for it, but nobody can sign in to Grafana before", s.SignIn))
	}
	if s.Switch != "" {
		lines = append(lines, fmt.Sprintf("  %s has the starter's host for the dead man's switch: put in yours. LGTM does not wait for it, but the switch is not pinged before", s.Switch))
	}
	return lines
}

func missing(cluster string, m entail.Missing) string {
	keys := strings.Join(m.Keys, ", ")
	switch m.Lack {
	case entail.NoGateway:
		return fmt.Sprintf("%s, the shared gateway, is not in %s: add it with `autark8s cluster component add %s %s`", entail.Gateway, cluster, cluster, entail.Gateway)
	case entail.NoFile:
		switch {
		case m.Secret != "":
			return fmt.Sprintf("%s is not there, the Secret %s with %s: make it with `autark8s secret new --k8s-secret %s %s %s` and fill it in with `sops edit`, or take its line out of %s if you do without it", m.File, m.Secret, keys, m.Secret, m.File, strings.Join(m.Keys, " "), m.NamedBy)
		case m.NamedBy != "":
			return fmt.Sprintf("%s is not there, and %s names it: add the file, or take its line out", m.File, m.NamedBy)
		}
		return fmt.Sprintf("%s is not there: add it, as a kustomization", m.File)
	case entail.NoPlatform:
		return fmt.Sprintf("%s does not take in the platform's LGTM: add ../../../autark8s/apps/lgtm to its resources. If the cluster runs another stack than the platform's, state that by its address, with `autark8s observability set --url <address>`", m.File)
	case entail.NoValue:
		return fmt.Sprintf("%s has no value for %s: fill it in with `sops edit %s`", m.File, keys, m.File)
	case entail.StartersValue:
		return fmt.Sprintf("%s has the starter's example, or nothing, for %s: put in your object store's, and create the buckets", m.File, keys)
	case entail.StartersHost:
		return fmt.Sprintf("%s lets the stores reach the starter's example, %s: put in your object store's endpoint", m.File, m.Host)
	case entail.NoPassword:
		return fmt.Sprintf("%s, the users the ingest accepts, has nobody to list: no writer has a password yet. `autark8s host configure` makes the hosts', and `autark8s cluster sync` that of another cluster that sends", m.File)
	}
	return fmt.Sprintf("%s, the users the ingest accepts, takes a key that opens the writers' passwords: an admin makes it with `autark8s cluster sync %s`", m.File, cluster)
}

// slackNote says how the tenants' alerts get to Slack, for a project without the file of its webhooks.
func slackNote(t entail.Tenants) []string {
	if len(t.Known) == 0 {
		return nil
	}
	return []string{fmt.Sprintf("no tenant's alerts are sent anywhere yet. To send them to Slack, make the file of the webhooks with `autark8s secret new --k8s-secret lgtm/alertmanager-slack %s %s`, fill it in with `sops edit`, and run `autark8s cluster sync %s`", t.Slack, strings.Join(t.Known, " "), t.Ingest)}
}

// StackNotes says what the LGTM of the ingest of the project at root waits for; nothing when that can't be read, which the checks report.
func StackNotes(root string) []string {
	s, err := entail.StackNotes(root)
	if err != nil || s.Listed {
		return nil
	}
	lines := Stack(s, entail.Tenants{})
	for i := range lines {
		lines[i] = "lgtm: " + lines[i]
	}
	return lines
}
