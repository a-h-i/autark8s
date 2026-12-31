// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/etcdrestore"
	"github.com/a-h-i/autark8s/cli/internal/etcdsnapshot"
)

func snapshotRestoreCommand() *cobra.Command {
	var node string
	var gone []string
	cmd := &cobra.Command{
		Use:   "restore <cluster> <file>",
		Short: "Start a cluster's etcd from a snapshot, on a control plane whose etcd waits",
		Long: "Starts etcd from a snapshot, encrypted or plain, on one control plane, and says whether etcd took it. Every change made after the snapshot is lost. It is a step of the runbooks for a control plane that failed, which bring the control plane to where its etcd waits: the command wipes nothing and makes no VM.\n\n" +
			"It checks the file as `autark8s cluster snapshot verify` does. Then every control plane has to wait for a bootstrap, and it restores on the first by name, or on the one `--node` names; the others join it. It refuses beside an etcd that runs or has data, and beside a control plane that doesn't answer unless `--gone` names it, since a restore there makes a second cluster. It needs Talos 1.15 or newer on the nodes.\n\n" +
			"In a terminal it asks before it restores; elsewhere it restores nothing without `--apply`. Sending the snapshot may take up to 30 minutes, and etcd then has five to start. When it says that the outcome is unknown, don't restore or wipe again: it names the commands that only look. " +
			"It needs your age key. While it runs, the plain snapshot is in a folder of its own in `TMPDIR`, which only you can read. The file you give stays as it is.",
		Example:           "  autark8s cluster snapshot restore ci ci-2026-12-30T12:15:00Z.snap.zst.age",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completion.Names(completion.Cluster),
		RunE: func(cmd *cobra.Command, args []string) error {
			return restoreSnapshot(cmd, args[0], args[1], node, gone)
		},
	}
	cmd.Flags().StringVar(&node, "node", "", "restore on the control plane of that name")
	cmd.Flags().StringArrayVar(&gone, "gone", nil, "a control plane that doesn't answer, whose VM and disk you checked are gone; repeat it")
	_ = cmd.RegisterFlagCompletionFunc("node", completion.ControlPlane)
	_ = cmd.RegisterFlagCompletionFunc("gone", completion.ControlPlane)
	interact.AddApply(cmd)
	return cmd
}

func restoreSnapshot(cmd *cobra.Command, cluster, file, node string, gone []string) error {
	ctx, out := cmd.Context(), cmd.ErrOrStderr()
	nothing := func(err error) error {
		if ctx.Err() != nil {
			return err
		}
		return fmt.Errorf("nothing was restored: %w", err)
	}
	env, stated, err := take(cmd, cluster, reaching...)
	if err != nil {
		return nothing(err)
	}
	folder, err := os.MkdirTemp("", "autark8s-snapshot-*")
	if err != nil {
		return nothing(err)
	}
	defer os.RemoveAll(folder)
	plain := filepath.Join(folder, "snapshot")
	found, err := etcdsnapshot.ReadTo(ctx, file, plain, ownKeys(ctx, env))
	if err != nil {
		return nothing(err)
	}
	if err := checkOwn(ctx, env, found, cluster, file); err != nil {
		return nothing(err)
	}

	talos, remove, err := etcdrestore.Connect(ctx, env, stated)
	if err != nil {
		return nothing(err)
	}
	defer remove()
	find := func(node string, gone []string) (etcdrestore.Target, error) {
		target, err := talos.Find(ctx, node, gone)
		if err == nil {
			err = checkClock(target, found, file)
		}
		if err != nil {
			return target, nothing(err)
		}
		return target, nil
	}
	target, err := find(node, gone)
	if err != nil {
		return err
	}

	fmt.Fprintf(out, "cluster: %s\ncontrol plane: %s\nsnapshot: %s\nrevision: %d\ntaken: %s\n", cluster, target.Name, file, found.Revision, taken(file))
	if whose := elsewhere(found, stated); whose != "" {
		fmt.Fprintln(out, whose)
	}
	fmt.Fprintln(out, "every change made after the snapshot is lost")
	var warned []string
	for _, absent := range target.Gone {
		warned = append(warned, absent.Name)
		fmt.Fprintf(out, "warning: %s does not answer: %v\nIf it still runs, or ever starts again with its disk, this restore makes a second cluster beside it\n", absent.Name, absent.Why)
	}
	yes, err := interact.New(cmd).Confirm(fmt.Sprintf("start etcd of %s from this snapshot, on %s?", cluster, target.Name), "nothing was restored")
	if err != nil || !yes {
		return err
	}
	if target, err = find(target.Name, warned); err != nil {
		return err
	}
	if err := etcdsnapshot.Raise(ctx, plain, target.Time.UnixMilli()); err != nil {
		return nothing(err)
	}
	fmt.Fprintf(out, "sending the snapshot to %s, and waiting for its etcd\n", target.Name)
	if err := talos.Recover(ctx, target, plain); err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "etcd of %s runs on %s, with the snapshot's state\n", cluster, target.Name)
	return nil
}

// checkClock refuses a node whose time can't be the revision that etcd goes on from.
func checkClock(target etcdrestore.Target, found etcdsnapshot.Snapshot, file string) error {
	at, _ := etcdsnapshot.TakenAt(file)
	if target.Time.UnixMilli() > found.Revision && target.Time.After(at) {
		return nil
	}
	return fmt.Errorf("the clock of %s is wrong: it says %s, which is not after the snapshot's time or revision", target.Name, target.Time.Format(time.RFC3339))
}
