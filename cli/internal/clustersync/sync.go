// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"context"
	"fmt"
	"io"

	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
	"github.com/a-h-i/autark8s/cli/internal/upgrade"
)

// The IDs of the steps, each one kind of change.
const (
	KubernetesStep = "kubernetes"
	DNSStep        = "dns"
	FilesStep      = "files"
	VMsStep        = "vms"
)

// Decide gives the steps of a sync in their order, or the guards' refusal of the facts as an upgrade leaves them.
func Decide(f Facts) ([]string, error) {
	var steps []string
	after := f
	if f.upgrades() {
		steps = append(steps, KubernetesStep)
		after = upgraded(f)
	}
	if err := refusal(after); err != nil {
		return nil, err
	}
	for _, change := range []struct {
		id  string
		due bool
	}{{DNSStep, f.DNS}, {FilesStep, f.Files}, {VMsStep, f.VMs}} {
		if change.due {
			steps = append(steps, change.id)
		}
	}
	return steps, nil
}

// Changes is what the steps of a sync make their changes with.
type Changes struct {
	// Kubernetes is used only where the sync upgrades.
	Kubernetes Kubernetes
	DNS        dns.Plan
	Files      entail.Plan
	// WriteFiles writes Files and names what it wrote.
	WriteFiles func(context.Context) error
	// VMs is the root whose plan, Machines, is saved in PlanFile.
	VMs         tofu.Root
	Machines    tofu.Plan
	PlanFile    string
	Out, ErrOut io.Writer
	// Upgraded, when not nil, gets the facts as the upgrade leaves them, once it is done.
	Upgraded func(Facts)
}

// Sync is the plan of the steps that Decide gave for the facts. Each waits for all before it.
func Sync(f Facts, ids []string, c Changes) (syncplan.Plan, error) {
	facts := &timeline{[]Facts{f}}
	dnsStep, dnsLines := dnsTitle(c.DNS.Changes())
	step := map[string]syncplan.Step{
		KubernetesStep: c.Kubernetes.beforeChanges(f, len(ids) > 1),
		DNSStep:        {Title: dnsStep, Lines: dnsLines, Run: func(ctx context.Context) error { return c.DNS.Apply(ctx, c.Out) }},
		FilesStep:      {Title: filesTitle(c.Files.Changes), Run: c.WriteFiles},
		VMsStep: {
			Title: "Machines", Lines: c.Machines.Lines(),
			Guard: func(context.Context) error { return refusal(facts.newest()) },
			Run: func(ctx context.Context) error {
				root, err := c.VMs.WithCertificate(ctx)
				if err != nil {
					return err
				}
				return root.Apply(ctx, c.PlanFile, c.Out, c.ErrOut)
			},
		},
	}
	var steps []syncplan.Step
	for i, id := range ids {
		s := step[id]
		s.ID, s.Needs = id, ids[:i]
		if id == KubernetesStep || id == DNSStep {
			s.Guard = func(context.Context) error { return c.Files.Conflicts() }
		}
		steps = append(steps, s)
	}
	return syncplan.New(steps, recording(facts, KubernetesStep, upgraded, c.Upgraded))
}

// recording adds the facts as effect leaves them once the step with the ID is done, and tells told of them when it is not nil.
func recording(facts *timeline, id string, effect func(Facts) Facts, told func(Facts)) syncplan.Middleware {
	return func(s syncplan.Step) syncplan.Step {
		if s.ID != id {
			return s
		}
		verify := s.Verify
		s.Verify = func(ctx context.Context) error {
			if err := verify(ctx); err != nil {
				return err
			}
			facts.add(effect(facts.newest()))
			if told != nil {
				told(facts.newest())
			}
			return nil
		}
		return s
	}
}

// beforeChanges is the upgrade as a sync runs it, with other changes after it or alone.
func (k Kubernetes) beforeChanges(f Facts, changes bool) syncplan.Step {
	name, version, out := k.cluster.Name, k.run.Version, k.run.Out
	now := ""
	// none ends what is said of a run that stops, where there are changes to leave.
	none := ""
	// The upgrade command visits every node whatever the machine configs name, so it is the way on after any stop.
	wayOn := fmt.Sprintf("`autark8s cluster upgrade %s`, then `autark8s cluster sync %s`", name, name)
	k.Again = "Run " + wayOn
	if changes {
		now = ": now the plan's changes"
		none = ", and none of the plan's changes are made"
		k.Again = "none of the plan's changes are made. " + k.Again
	}
	k.Kept = "no version changed" + none
	k.FailedDry = f.heldFix()
	return syncplan.Step{
		Title: kubernetesTitle(f),
		Preview: func(ctx context.Context) error {
			fmt.Fprintf(k.run.ErrOut, "waiting for talosctl's dry run, which pulls the images of Kubernetes %s to every node of %s\n", f.File, name)
			found, err := k.Preview(ctx)
			if err != nil && ctx.Err() == nil {
				k.nameUnfiled(found)
			}
			return err
		},
		Run: k.Run,
		Verify: func(ctx context.Context) error {
			behind := k.LeftBehind(ctx)
			switch {
			case ctx.Err() != nil:
				return fmt.Errorf("%w: %s is upgraded to Kubernetes %s%s", ctx.Err(), name, version, none)
			case behind:
				return fmt.Errorf("%s is not on Kubernetes %s on every node%s: run %s", name, version, none, wayOn)
			}
			fmt.Fprintf(out, "upgraded %s to Kubernetes %s%s\n", name, version, now)
			return nil
		},
	}
}

// nameUnfiled names each node that Kubernetes lists and the cluster's file does not, which an upgrade waits for.
func (k Kubernetes) nameUnfiled(found upgrade.State) {
	for _, n := range found.Nodes {
		if n.Unfiled {
			fmt.Fprintf(k.run.ErrOut, "%s is not in the cluster's file, but Kubernetes still lists it. If it is gone for good, run `kubectl delete node %s`, then sync again\n", n.Name, n.Name)
		}
	}
}
