// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"context"
	"fmt"

	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/upgrade"
)

// Upgrade is the plan of cluster upgrade: Kubernetes, whether an upgrade is due or not.
func Upgrade(k Kubernetes) (syncplan.Plan, error) {
	name, version := k.cluster.Name, k.run.Version
	k.Kept = "no version changed"
	k.Again = fmt.Sprintf("run `autark8s cluster upgrade %s` again", name)
	return syncplan.New([]syncplan.Step{{
		ID: KubernetesStep,
		Preview: func(ctx context.Context) error {
			_, err := k.Preview(ctx)
			return err
		},
		Run: k.Run,
		Verify: func(ctx context.Context) error {
			if k.LeftBehind(ctx) {
				return fmt.Errorf("%s is not on Kubernetes %s on every node: %s", name, version, k.Again)
			}
			return nil
		},
	}})
}

// BeforeChanges upgrades once ready lets it, where only the upgrade keeps the cluster from its file. told gets the facts as it leaves them.
func (k Kubernetes) BeforeChanges(ready func() error, told func(Facts)) Strategy {
	return func(facts *timeline) []syncplan.Step {
		f := facts.newest()
		if !f.Upgrades() {
			return nil
		}
		done := func() {
			facts.add(upgraded(f))
			told(facts.newest())
		}
		return []syncplan.Step{k.beforeChanges(f, ready, done)}
	}
}

// beforeChanges is the upgrade in the words of a sync, with other changes after it or alone.
func (k Kubernetes) beforeChanges(f Facts, ready func() error, done func()) syncplan.Step {
	name, version, out := k.cluster.Name, k.run.Version, k.run.Out
	now := ""
	// none ends what is said of a run that stops, where there are changes to leave.
	none := ""
	// The upgrade command visits every node whatever the machine configs name, so it is the way on after any stop.
	wayOn := fmt.Sprintf("`autark8s cluster upgrade %s`, then `autark8s cluster sync %s`", name, name)
	k.Again = "Run " + wayOn
	if f.DNS || f.Files || f.VMs {
		now = ": now the plan's changes"
		none = ", and none of the plan's changes are made"
		k.Again = "none of the plan's changes are made. " + k.Again
	}
	k.Kept = "no version changed" + none
	k.FailedDry = f.heldFix()
	return syncplan.Step{
		ID: KubernetesStep, Title: kubernetesTitle(f),
		Preview: func(ctx context.Context) error {
			fmt.Fprintf(k.run.ErrOut, "waiting for talosctl's dry run, which pulls the images of Kubernetes %s to every node of %s\n", f.File, name)
			found, err := k.Preview(ctx)
			if err != nil && ctx.Err() == nil {
				k.nameUnfiled(found)
			}
			return err
		},
		Guard: func(context.Context) error { return ready() },
		Run:   k.Run,
		Verify: func(ctx context.Context) error {
			behind := k.LeftBehind(ctx)
			switch {
			case ctx.Err() != nil:
				return fmt.Errorf("%w: %s is upgraded to Kubernetes %s%s", ctx.Err(), name, version, none)
			case behind:
				return fmt.Errorf("%s is not on Kubernetes %s on every node%s: run %s", name, version, none, wayOn)
			}
			fmt.Fprintf(out, "upgraded %s to Kubernetes %s%s\n", name, version, now)
			done()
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

// kubernetesTitle says from which versions to which the upgrade goes.
func kubernetesTitle(f Facts) string {
	return fmt.Sprintf("Kubernetes %s -> %s, one component and one node at a time", f.From(), f.File)
}
