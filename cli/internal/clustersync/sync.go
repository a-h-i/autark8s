// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"context"
	"io"

	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
)

// The names of the parts, each one kind of change, and the IDs of their steps.
const (
	SnapshotStep   = "snapshot"
	KubernetesStep = "kubernetes"
	DNSStep        = "dns"
	FilesStep      = "files"
	VMsStep        = "vms"
)

// Changes is what the parts of a sync make their changes with, and what they say of them.
type Changes struct {
	// Snapshot and Kubernetes are used only where the facts say that the sync upgrades.
	Snapshot   *Snapshot
	Kubernetes Kubernetes
	DNS        dns.Plan
	Files      entail.Plan
	// Volumes are read only where Files takes TopoLVM away.
	Volumes Volumes
	// WriteFiles writes Files and names what it wrote.
	WriteFiles func(context.Context) error
	// VMs is the root whose plan, Machines, is saved in PlanFile.
	VMs         tofu.Root
	Machines    tofu.Plan
	PlanFile    string
	Out, ErrOut io.Writer
	// Upgraded gets the facts as the upgrade leaves them, once it is done.
	Upgraded func(Facts)
}

// Sync is the strategy of cluster sync: each kind of change that the facts call for, and what it waits for.
func Sync(f Facts, c Changes) syncplan.Part {
	facts := &timeline{[]Facts{f}}
	snapshot := syncplan.Part{Name: SnapshotStep}
	upgrade := syncplan.Part{Name: KubernetesStep}
	if f.Upgrades() {
		snapshot = c.Snapshot.part()
		upgraded := func(f Facts) {
			facts.add(f)
			c.Upgraded(f)
		}
		upgrade.Steps = []syncplan.Step{c.Kubernetes.beforeChanges(f, f.DNS || f.Files || f.VMs, c.Files.Conflicts, upgraded)}
	}
	return syncplan.Part{
		Name: "sync",
		Parts: []syncplan.Part{
			snapshot, upgrade,
			dnsChanges(f, c.DNS, c.Files.Conflicts, c.Out),
			fileChanges(f, c.Files, c.Volumes, c.WriteFiles),
			vmChanges(facts, c.VMs, c.Machines, c.PlanFile, c.Out, c.ErrOut),
		},
		After: map[string][]syncplan.Edge{
			KubernetesStep: {{Part: SnapshotStep}},
			DNSStep:        {{Part: KubernetesStep, Once: syncplan.HasEnded}},
			FilesStep:      {{Part: DNSStep, Once: syncplan.HasEnded}},
			VMsStep:        {{Part: KubernetesStep}, {Part: DNSStep}},
		},
	}
}
