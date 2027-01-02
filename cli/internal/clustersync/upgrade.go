// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/upgrade"
)

// RequireQuorum checks the cluster before a direct upgrade, which has no OpenTofu plan.
func (k Kubernetes) RequireQuorum(ctx context.Context) error {
	q := checkQuorum(ctx, k.run.Env, k.run.Talosconfig, k.cluster, nil)
	if ctx.Err() != nil || q.HasMajority() {
		return ctx.Err()
	}
	lines := append(quorumProblems(q), withoutQuorum(q, k.cluster.Name, "upgrade"))
	return errors.New(strings.Join(lines, "\n"))
}

// Upgrade is the strategy of cluster upgrade: Kubernetes, whether an upgrade is due or not.
func Upgrade(k Kubernetes) syncplan.Part {
	name, version := k.cluster.Name, k.run.Version
	k.Again = fmt.Sprintf("run `autark8s cluster upgrade %s` again", name)
	return syncplan.Part{Name: "upgrade", Parts: []syncplan.Part{{Name: KubernetesStep, Steps: []syncplan.Step{{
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
	}}}}}
}

// beforeChanges is the upgrade in the words of a sync, once ready lets it; changes is whether others follow. done gets the facts as it
// leaves them.
func (k Kubernetes) beforeChanges(f Facts, changes bool, ready func() error, done func(Facts)) syncplan.Step {
	name, version := k.cluster.Name, k.run.Version
	// The upgrade command visits every node whatever the machine configs name, so it is the way on after any stop.
	wayOn := fmt.Sprintf("`autark8s cluster upgrade %s`, then `autark8s cluster sync %s`", name, name)
	now, run := "", ": run "+wayOn
	k.Again = "Run " + wayOn
	if changes {
		// The end of a run with more changes names the way on.
		now, run, k.Again = ": now the plan's changes", "", ""
	}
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
		Guard: func(context.Context) error { return ready() },
		Run:   k.Run,
		Verify: func(ctx context.Context) error {
			behind := k.LeftBehind(ctx)
			switch {
			case ctx.Err() != nil:
				return fmt.Errorf("%w: %s is upgraded to Kubernetes %s", ctx.Err(), name, version)
			case behind:
				return fmt.Errorf("%s is not on Kubernetes %s on every node%s", name, version, run)
			}
			k.tell(syncplan.Message{Text: fmt.Sprintf("upgraded %s to Kubernetes %s%s", name, version, now)})
			done(upgraded(f))
			return nil
		},
	}
}

// nameUnfiled names each node that Kubernetes lists and the cluster's file does not, which an upgrade waits for.
func (k Kubernetes) nameUnfiled(found upgrade.State) {
	for _, n := range found.Nodes {
		if n.Unfiled {
			k.warn(fmt.Sprintf("%s is not in the cluster's file, but Kubernetes still lists it. If it is gone for good, run `kubectl delete node %s`, then sync again", n.Name, n.Name))
		}
	}
}

// kubernetesTitle says from which versions to which the upgrade goes.
func kubernetesTitle(f Facts) string {
	return fmt.Sprintf("Kubernetes %s -> %s, one component and one node at a time", f.From(), f.File)
}
