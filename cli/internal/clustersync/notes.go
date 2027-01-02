// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/effects"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

// FileNotes says what the cluster's files leave to the operator. unstated are the DNS writers without an identity.
func FileNotes(cluster string, files entail.Plan, unstated []string) syncplan.Part {
	said := slices.Concat(
		warnings("", effects.Unwritten(cluster, files)),
		information("", effects.Unstated(cluster, files, unstated)),
		ingestIssuer(cluster, files),
		stackNotes(files),
		alloyNotes(cluster, files),
		warnings("tenants: ", effects.Tenants(files.Tenants)))
	// A sync needs an admin's key, so a list it does not open is worth a line.
	if p := files.Passwords; len(p.Made) == 0 && len(p.Unopened) > 0 && (p.NoList || slices.Contains(p.Unopened, p.List)) {
		said = append(said, warnings("alloy: ", []string{effects.NotCompared(p)})...)
	}
	return notes(FilesStep, said)
}

func ingestIssuer(cluster string, files entail.Plan) []syncplan.Message {
	if !files.SelfSignsIngest {
		return nil
	}
	return warnings("", []string{effects.SelfSignedIngest(cluster, false)})
}

func stackNotes(files entail.Plan) []syncplan.Message {
	lines := effects.Stack(files.Stack, files.Tenants)
	if files.Stack.Listed && len(lines) > 0 {
		return append(information("lgtm: ", lines[:1]), warnings("lgtm: ", lines[1:])...)
	}
	return warnings("lgtm: ", lines)
}

func alloyNotes(cluster string, files entail.Plan) []syncplan.Message {
	var said []syncplan.Message
	if line := effects.AlloyRemoved(cluster, files.Alloy); line != "" {
		said = append(said, warnings("", []string{line})...)
	}
	said = append(said, warnings("alloy: ", effects.Alloy(cluster, files.Alloy))...)
	if line := effects.Resent(files.Resent); line != "" {
		said = append(said, warnings("", []string{line})...)
	}
	if line := effects.HostsPassword(files.Passwords); line != "" {
		said = append(said, information("alloy: ", []string{line})...)
	}
	return append(said, warnings("alloy: ", effects.Passwords(files.Passwords))...)
}

// SnapshotNotes says what becomes of the cluster's scheduled etcd snapshots in a sync of its control planes too.
func SnapshotNotes(cluster string, s entail.Snapshots) syncplan.Part {
	lines := effects.Snapshots(cluster, s, false)
	if s.Action == entail.Remove {
		return notes("snapshots", warnings("", lines))
	}
	return notes("snapshots", information("", lines))
}

// DNSNotes says what the DNS leaves to the operator, and the fallbacks it takes.
func DNSNotes(plan dns.Plan) syncplan.Part {
	var said []syncplan.Message
	for _, n := range plan.Notes() {
		said = append(said, syncplan.Message{Text: "dns: " + n.Text, Warning: n.Warning})
	}
	return notes(DNSStep, said)
}

// LockNotes says that the run changed OpenTofu's lock file, which its plan needed.
func LockNotes(file string) syncplan.Part {
	return notes(VMsStep, warnings("", []string{"changed " + file + ": commit it"}))
}

// VersionNotes names the nodes that were not checked, and what the plan does to the versions beside an upgrade.
func VersionNotes(f Facts) syncplan.Part {
	said := warnings("", f.Lines())
	for i := range said {
		said[i].Stderr = true
	}
	return notes(KubernetesStep, said)
}

// notes is a part that says something and changes nothing.
func notes(name string, said []syncplan.Message) syncplan.Part {
	part := syncplan.Part{Name: name}
	if len(said) > 0 {
		part.Steps = []syncplan.Step{{Messages: said}}
	}
	return part
}

func warnings(prefix string, lines []string) []syncplan.Message {
	said := information(prefix, lines)
	for i := range said {
		said[i].Warning = true
	}
	return said
}

// information makes messages of the lines, each after the prefix. One that is indented belongs to the message above it.
func information(prefix string, lines []string) []syncplan.Message {
	var said []syncplan.Message
	for _, line := range lines {
		if last := len(said) - 1; last >= 0 && strings.HasPrefix(line, "  ") {
			said[last].Lines = append(said[last].Lines, prefix+line)
			continue
		}
		said = append(said, syncplan.Message{Text: prefix + line})
	}
	return said
}
