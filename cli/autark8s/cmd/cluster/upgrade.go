// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/planrun"
	"github.com/a-h-i/autark8s/cli/internal/buildinfo"
	"github.com/a-h-i/autark8s/cli/internal/clustersync"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/runtimedir"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func upgradeCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "upgrade <cluster>",
		Short: "Upgrade a cluster's Kubernetes to the version of its topology file",
		Long: "Brings the cluster to `kubernetes_version` of `topology/clusters/<cluster>.yaml`, with the `talosctl upgrade-k8s` of the project. No flag takes a version.\n\n" +
			"Before the dry run it requires a healthy majority of etcd voters, an admin age key in `autark8s.yaml` and a writable current folder. It lists the snapshot and the upgrade, then runs `talosctl`'s dry run and shows it: each component's change on each node. The dry run changes no version, but it pulls the new images onto every node and applies each control plane's machine config again.\n\n" +
			"After the dry run it checks that every node is `Ready` and that etcd is healthy on every control plane, and names what is not: an upgrade can stop halfway while that lasts. The check refuses nothing: the question still follows, and `--apply` still upgrades. It checks again after a dry run or an upgrade that failed or took too long.\n\n" +
			"After a yes or `--apply` it saves a fresh etcd snapshot as `<cluster>-<time>.snap.zst.age` in the current folder, encrypted to the admins. If that fails, fix the cause and run this command again. Outside a terminal it stops after the dry run unless given `--apply`. The upgrade goes one component and one node at a time, and its progress is shown as it happens. When it succeeds, run `autark8s cluster sync <cluster>`.\n\n" +
			"After an upgrade that succeeded it checks once more, with the version each node's kubelet reports, and says whether every node is `Ready` on the file's version. A node on another version is named, and the command then fails instead of saying `upgraded`. A node that is not `Ready`, an etcd that is not healthy and a read that failed are named and fail nothing.\n\n" +
			"The start, one image pull, one component on one node, and the manifests may each take 10 minutes; a step that takes longer is stopped. " +
			"When the upgrade stops, for that or because `talosctl` failed or you interrupted it, it lists the components that this run finished on each node; what an earlier run finished may be missing from the list. Running the command again carries on from there. " +
			"A node that was in the middle of a step may finish it by itself. No `talosctl` is left running when the command ends.\n\n" +
			"It reaches the cluster with a talosconfig whose certificate lasts 12 hours, and a kubeconfig for the check, both made for this run and removed after it, so it needs your age key.",
		Example:           "  autark8s cluster upgrade ci\n  autark8s cluster upgrade ci --apply",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completion.Names(completion.Cluster),
		RunE: func(cmd *cobra.Command, args []string) error {
			// A reader of the output that is gone must not end the command before talosctl does.
			broken := make(chan os.Signal, 1)
			signal.Notify(broken, syscall.SIGPIPE)
			defer signal.Stop(broken)
			name, err := clusterName(cmd, args)
			if err != nil {
				return err
			}
			env, c, err := take(cmd, name, append([]string{"kubernetes_version"}, reaching...)...)
			if err != nil {
				return err
			}
			dir, remove, err := runtimedir.Private(cmd.Context(), env, name)
			if err != nil {
				return err
			}
			defer remove()
			k, err := newKubernetes(cmd, env, c, dir)
			if err != nil {
				return err
			}
			if err := k.RequireQuorum(cmd.Context()); err != nil {
				return err
			}
			snapshot, err := upgradeSnapshot(cmd, env, c)
			if err != nil {
				return err
			}
			return runUpgrade(cmd, c, &snapshot, k)
		},
	}
	interact.AddApply(cmd)
	return cmd
}

// newKubernetes is the upgrade to the version of the cluster's file, with what it needs written into dir.
func newKubernetes(cmd *cobra.Command, env tool.Env, c topology.Cluster, dir string) (clustersync.Kubernetes, error) {
	k, err := clustersync.NewKubernetes(cmd.Context(), env, c, dir, cmd.OutOrStdout(), cmd.ErrOrStderr(), planrun.Tell(cmd))
	if err != nil {
		return k, err
	}
	k.Docs = release.DocsURL(buildinfo.Parse(cmd.Root().Version).Tag())
	return k, nil
}

// runUpgrade previews the plan, asks, and runs it.
func runUpgrade(cmd *cobra.Command, c topology.Cluster, snapshot *clustersync.Snapshot, k clustersync.Kubernetes) error {
	plan, err := syncplan.New(clustersync.Upgrade(snapshot, k))
	if err != nil {
		return err
	}
	name, version := c.Name, c.KubernetesVersion
	return planrun.Run{
		Plan: plan, Subject: name,
		Question:  fmt.Sprintf("upgrade %s to Kubernetes %s?", name, version),
		Unchanged: name + "'s Kubernetes version is unchanged",
		Closing: func(ended syncplan.Results) []output.Part {
			if !ended.Done(clustersync.SnapshotStep) {
				return []output.Part{output.Message{Stderr: true, Text: fmt.Sprintf("run `autark8s cluster upgrade %s` again", name)}}
			}
			if !ended.Done(clustersync.KubernetesStep) {
				return snapshot.Reminder(ended)
			}
			return []output.Part{output.Message{Text: fmt.Sprintf("upgraded %s to Kubernetes %s: run `autark8s cluster sync %s` next", name, version, name)}}
		},
	}.Do(cmd)
}
