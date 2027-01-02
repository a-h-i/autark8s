// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"filippo.io/age"
	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/planrun"
	"github.com/a-h-i/autark8s/cli/internal/access"
	"github.com/a-h-i/autark8s/cli/internal/clustersync"
	"github.com/a-h-i/autark8s/cli/internal/etcdsnapshot"
	"github.com/a-h-i/autark8s/cli/internal/etcdtake"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func snapshotCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "snapshot",
		Short: "Take a snapshot of a cluster's etcd, check one, open one, and restore one",
	}
	cmd.AddCommand(snapshotTakeCommand(), snapshotDecryptCommand(), snapshotVerifyCommand(), snapshotRestoreCommand())
	return cmd
}

func snapshotTakeCommand() *cobra.Command {
	var node string
	cmd := &cobra.Command{
		Use:   "take <cluster>",
		Short: "Save etcd's whole state in an encrypted file, in the current folder",
		Long: "Saves the state of the cluster's etcd as `<cluster>-<time>.snap.zst.age` in the current folder, which only you can read, compressed and encrypted to every admin's age key in `autark8s.yaml`. " +
			"Prints the file's path on stdout, and which control plane it is from on stderr. It changes nothing on the cluster.\n\n" +
			"It takes the snapshot from etcd's leader, or from another control plane whose etcd has one when the leader doesn't answer, and checks its SHA-256. When it fails or is interrupted, it leaves no file. " +
			"Without a leader an etcd may hold old state, so the command refuses; `--node` takes what the control plane you name holds, with or without a leader.\n\n" +
			"It needs your age key. Until the file is encrypted, the snapshot is in a folder of its own in `TMPDIR`, which only you can read.",
		Example:           "  autark8s cluster snapshot take ci",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completion.Names(completion.Cluster),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			p := model.Open(root)
			c, err := p.Cluster(args[0])
			if err != nil {
				return err
			}
			stated, err := c.Read(reaching...)
			if err != nil {
				return err
			}
			recipients, err := snapshotRecipients(p)
			if err != nil {
				return err
			}
			warn(cmd, p)
			env, err := tool.For(root)
			if err != nil {
				return err
			}
			here, err := os.Getwd()
			if err != nil {
				return err
			}
			taken, err := etcdtake.Take(cmd.Context(), env, stated, node, here, recipients)
			if err != nil {
				var nodes etcdtake.NoLeader
				if errors.As(err, &nodes) {
					return fmt.Errorf("%w\nTo save it as it is, name the control plane: --node %s", err, nodes[0])
				}
				return err
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "took a snapshot of %s from %s\n", args[0], taken.Node)
			if !taken.Leader {
				fmt.Fprintf(cmd.ErrOrStderr(), "warning: etcd on %s has no leader, so the snapshot may lack the cluster's last writes\n", taken.Node)
			}
			fmt.Fprintln(cmd.OutOrStdout(), taken.Path)
			return nil
		},
	}
	cmd.Flags().StringVar(&node, "node", "", "take it from the control plane of that name, also when its etcd has no leader")
	_ = cmd.RegisterFlagCompletionFunc("node", completion.ControlPlane)
	return cmd
}

func snapshotRecipients(p *model.Project) ([]age.Recipient, error) {
	settings, err := p.Settings()
	if err != nil {
		return nil, err
	}
	keys, err := settings.Keys()
	if err != nil {
		return nil, err
	}
	return keys.AgeRecipients()
}

func upgradeSnapshot(cmd *cobra.Command, env tool.Env, cluster topology.Cluster) (clustersync.Snapshot, error) {
	recipients, err := snapshotRecipients(model.Open(env.Root()))
	if err != nil {
		return clustersync.Snapshot{}, fmt.Errorf("cannot encrypt the etcd snapshot: %w", err)
	}
	here, err := os.Getwd()
	if err != nil {
		return clustersync.Snapshot{}, err
	}
	probe, err := os.CreateTemp(here, ".autark8s-*.snap.zst.age")
	if err == nil {
		err = errors.Join(probe.Close(), os.Remove(probe.Name()))
	}
	if err != nil {
		return clustersync.Snapshot{}, fmt.Errorf("cannot save the etcd snapshot in the current folder: %w", err)
	}
	return clustersync.Snapshot{Cluster: cluster, Env: env, Recipients: recipients, Folder: here, Tell: planrun.Tell(cmd)}, nil
}

// ownKeys gives the person's age keys, from where sops finds them.
func ownKeys(ctx context.Context, env tool.Env) etcdsnapshot.Identities {
	return func() ([]age.Identity, error) { return secrets.Identities(ctx, env) }
}

// checkOwn refuses a snapshot that the cluster's key doesn't show to be its own.
func checkOwn(ctx context.Context, env tool.Env, found etcdsnapshot.Snapshot, cluster, file string) error {
	key, err := access.EncryptionKey(ctx, env, cluster)
	if err != nil {
		return err
	}
	if err := found.CheckKey(key); err != nil {
		return fmt.Errorf("%s can't be taken for a snapshot of %s: %w", file, cluster, err)
	}
	return nil
}

// taken is when the snapshot was taken, for a person.
func taken(file string) string {
	at, ok := etcdsnapshot.TakenAt(file)
	if !ok {
		return "unknown, since the file's name doesn't say"
	}
	return at.UTC().Format(time.RFC3339) + ", by the file's name"
}

// elsewhere says that Cilium's settings in the snapshot name another cluster than the topology file; otherwise it is empty.
func elsewhere(found etcdsnapshot.Snapshot, stated topology.Cluster) string {
	whose := found.Elsewhere(stated.Name, stated.ID)
	if whose == "" {
		return ""
	}
	return fmt.Sprintf("%s. The topology file says %q and %d", whose, stated.Name, stated.ID)
}

func snapshotDecryptCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "decrypt <file>",
		Short: "Write the plain snapshot beside an encrypted one",
		Long: "Decrypts and decompresses a snapshot that `autark8s cluster snapshot take` or `talos-backup` wrote, and checks its SHA-256. " +
			"Writes it beside the file, under the same name without `.zst.age`, for you alone to read, and prints its path. The encrypted file stays as it is.\n\n" +
			"It never replaces a file, and leaves none when it fails. It needs an age key that the file is encrypted to, from where `sops` finds yours, and no project. " +
			"In the plain file a cluster's Secrets are still encrypted, and everything else can be read: delete it when it has served.",
		Example: "  autark8s cluster snapshot decrypt ci-2026-12-30T12:15:00Z.snap.zst.age",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			plain, err := etcdsnapshot.Decrypt(cmd.Context(), args[0], ownKeys(cmd.Context(), tool.Plain("")))
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), plain)
			return nil
		},
	}
}

func snapshotVerifyCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "verify <cluster> <file>",
		Short: "Check that a snapshot is whole and the cluster's own, before a restore",
		Long: "Checks a snapshot, encrypted or plain, and exits 1 unless it is whole and this cluster's: its SHA-256 has to match, and a Secret in it has to open with the encryption key in `talos/<cluster>/secrets.sops.yaml`. " +
			"Then it shows the cluster, etcd's revision, and when the snapshot was taken, which only the file's name can say. When Cilium's settings in the snapshot name another cluster or ID than the topology file, it says so, and still succeeds. An encrypted file has to end in `.snap.zst.age`, since the name says whether to decrypt it before a restore.\n\n" +
			"It asks no node, so it works while the cluster is down, and changes nothing. It needs your age key. While it runs, the plain snapshot is in a folder of its own in `TMPDIR`, which only you can read.",
		Example:           "  autark8s cluster snapshot verify ci ci-2026-12-30T12:15:00Z.snap.zst.age",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completion.Names(completion.Cluster),
		RunE: func(cmd *cobra.Command, args []string) error {
			cluster, file := args[0], args[1]
			env, stated, err := take(cmd, cluster, "id")
			if err != nil {
				return err
			}
			found, err := etcdsnapshot.Read(cmd.Context(), file, ownKeys(cmd.Context(), env))
			if err != nil {
				return err
			}
			if err := checkOwn(cmd.Context(), env, found, cluster, file); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "the snapshot is whole, and a Secret in it opens with the cluster's key\ncluster: %s\nrevision: %d\ntaken: %s\n", cluster, found.Revision, taken(file))
			if whose := elsewhere(found, stated); whose != "" {
				fmt.Fprintln(cmd.OutOrStdout(), whose)
			}
			return nil
		},
	}
}
