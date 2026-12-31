// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/access"
	"github.com/a-h-i/autark8s/cli/internal/buildinfo"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/runtimedir"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/upgrade"
)

// upgradeHours is how long the certificate of one run lasts.
const upgradeHours = 12

func upgradeCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "upgrade <cluster>",
		Short: "Upgrade a cluster's Kubernetes to the version of its topology file",
		Long: "Brings the cluster to `kubernetes_version` of `topology/clusters/<cluster>.yaml`, with the `talosctl upgrade-k8s` of the project. No flag takes a version.\n\n" +
			"It first runs `talosctl`'s dry run and shows it: each component's change on each node. The dry run changes no version, but it pulls the new images onto every node and applies each control plane's machine config again.\n\n" +
			"After the dry run it checks that every node is `Ready` and that etcd is healthy on every control plane, and names what is not: an upgrade can stop halfway while that lasts. The check refuses nothing: the question still follows, and `--apply` still upgrades. It checks again after a dry run or an upgrade that failed or took too long.\n\n" +
			"In a terminal it then asks before it upgrades; elsewhere it ends after the dry run unless given `--apply`. The upgrade goes one component and one node at a time, and its progress is shown as it happens. When it succeeds, run `autark8s cluster sync <cluster>`.\n\n" +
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
			u, err := newUpgrading(cmd, env, c, dir)
			if err != nil {
				return err
			}
			u.kept = "no version changed"
			u.again = fmt.Sprintf("run `autark8s cluster upgrade %s` again", name)
			return u.do(cmd.Context())
		},
	}
	interact.AddApply(cmd)
	return cmd
}

// upgrading is one run of talosctl's upgrade, of cluster upgrade or of a sync that upgrades first.
type upgrading struct {
	cmd     *cobra.Command
	cluster topology.Cluster
	run     upgrade.Run
	// dir is the run's private folder.
	dir string
	// kept says what a dry run that ends the run leaves.
	kept string
	// again begins the line on carrying on.
	again string
	// failedDry is said after a dry run that failed or took too long, when not empty.
	failedDry string
}

// newUpgrading is a run to the version of the cluster's file, with a certificate that outlasts it written into dir.
func newUpgrading(cmd *cobra.Command, env tool.Env, c topology.Cluster, dir string) (upgrading, error) {
	certificate, err := access.Mint(cmd.Context(), env, c.Name, access.AdminRole, upgradeHours)
	if err != nil {
		return upgrading{}, err
	}
	talosconfig, err := certificate.Talosconfig(c, dir)
	if err != nil {
		return upgrading{}, err
	}
	return upgrading{cmd: cmd, cluster: c, dir: dir, run: upgrade.Run{
		Env: env, Talosconfig: talosconfig, Version: c.KubernetesVersion, Out: cmd.OutOrStdout(), ErrOut: cmd.ErrOrStderr(),
	}}, nil
}

func (u upgrading) do(ctx context.Context) error {
	name, version := u.cluster.Name, u.run.Version
	if _, err := u.preview(ctx); err != nil {
		return err
	}
	yes, err := interact.New(u.cmd).Confirm(fmt.Sprintf("upgrade %s to Kubernetes %s?", name, version), name+"'s Kubernetes version is unchanged")
	if err != nil || !yes {
		return err
	}
	if err := u.apply(ctx); err != nil {
		return err
	}
	if u.verify(ctx) {
		return fmt.Errorf("%s is not on Kubernetes %s on every node: run `autark8s cluster upgrade %s` again", name, version, name)
	}
	fmt.Fprintf(u.cmd.OutOrStdout(), "upgraded %s to Kubernetes %s: run `autark8s cluster sync %s` next\n", name, version, name)
	return nil
}

// preview shows talosctl's dry run and checks etcd and the nodes; it fails where the upgrade can't be offered. It returns what
// the check read.
func (u upgrading) preview(ctx context.Context) (upgrade.State, error) {
	shown, err := u.run.Do(ctx, true)
	if err != nil {
		stopped := u.stopped("the dry run", shown, err, u.kept)
		found := u.run.Check(ctx, u.cluster, u.dir)
		u.sayStopped(found)
		if u.failedDry != "" && ctx.Err() == nil {
			fmt.Fprintln(u.cmd.ErrOrStderr(), u.failedDry)
		}
		return found, stopped
	}
	found := u.run.Check(ctx, u.cluster, u.dir)
	if ctx.Err() != nil {
		return found, fmt.Errorf("%w; %s", ctx.Err(), u.kept)
	}
	u.say(found)
	if !shown.Followed() {
		return found, fmt.Errorf("autark8s can't follow this talosctl's steps: its dry run of %s showed none it knows, so nothing is upgraded. It follows the talosctl the platform pins", u.cluster.Name)
	}
	if found.Fault() {
		fmt.Fprintln(u.cmd.ErrOrStderr(), "an upgrade can stop halfway while this lasts")
	}
	return found, nil
}

// apply runs the upgrade, and where it stops lists what is done, checks again and says how to carry on.
func (u upgrading) apply(ctx context.Context) error {
	done, err := u.run.Do(ctx, false)
	if err == nil {
		return nil
	}
	stopped := u.stopped("the upgrade", done, err, "")
	u.listDone(done)
	after := u.run.Check(ctx, u.cluster, u.dir)
	u.sayStopped(after)
	u.carryOn(done, after.Fault())
	return stopped
}

// verify checks the cluster after an upgrade, and says whether a kubelet is on another version.
func (u upgrading) verify(ctx context.Context) bool {
	after := u.run.Check(ctx, u.cluster, u.dir)
	after.Wanted = u.run.Version
	u.say(after)
	if after.Behind() {
		return true
	}
	if line := after.Confirmation(); line != "" {
		fmt.Fprintln(u.cmd.OutOrStdout(), line)
	}
	return false
}

// say prints what the check found.
func (u upgrading) say(s upgrade.State) {
	for _, line := range s.Lines() {
		fmt.Fprintln(u.cmd.ErrOrStderr(), line)
	}
}

// sayStopped prints what the check found after a run of talosctl that did not end well.
func (u upgrading) sayStopped(s upgrade.State) {
	u.say(s)
	docs := release.DocsURL(buildinfo.Parse(u.cmd.Root().Version).Tag())
	if line := s.Gone(docs); line != "" {
		fmt.Fprintln(u.cmd.ErrOrStderr(), line)
	}
}

// stopped is the error of a run of talosctl that did not end well; more is what else the person should know of it.
func (u upgrading) stopped(what string, p upgrade.Progress, err error, more string) error {
	var long upgrade.TooLong
	switch {
	case errors.As(err, &long):
		err = fmt.Errorf("%s of %s was stopped: %s", what, u.cluster.Name, u.slow(long))
		if more != "" {
			err = fmt.Errorf("%w; %s", err, more)
		}
		return err
	case errors.Is(err, context.Canceled):
		err = fmt.Errorf("%s of %s was cut off: %w", what, u.cluster.Name, err)
	}
	if more != "" {
		return fmt.Errorf("%w; %s", err, more)
	}
	return err
}

// slow says which step took too long, and what talosctl waited for.
func (u upgrading) slow(long upgrade.TooLong) string {
	step, limit := long.Step, upgrade.Lasting(upgrade.Limit)
	switch step.Kind {
	case upgrade.Pull:
		return fmt.Sprintf("pulling %s on %s took more than %s", step.Image, u.node(step.Node), limit)
	case upgrade.Manifests:
		return fmt.Sprintf("updating the manifests took more than %s", limit)
	case upgrade.Component:
		if step.Waiting == "" {
			return fmt.Sprintf("%s on %s took more than %s: talosctl had started its update", step.Component, u.node(step.Node), limit)
		}
		return fmt.Sprintf("%s on %s took more than %s: the last talosctl said of it was %q", step.Component, u.node(step.Node), limit, step.Waiting)
	}
	return fmt.Sprintf("the start took more than %s: talosctl showed no step", limit)
}

// node names the node at address as the cluster's file does, with the address talosctl prints.
func (u upgrading) node(address string) string {
	for _, n := range u.cluster.Nodes {
		if u.cluster.Address(n) == address {
			return upgrade.Named(n.Name, address)
		}
	}
	return address
}

// listDone lists every node with what this run finished on it.
func (u upgrading) listDone(p upgrade.Progress) {
	out := u.cmd.ErrOrStderr()
	var addresses []string
	for _, n := range u.cluster.Nodes {
		addresses = append(addresses, u.cluster.Address(n))
	}
	for _, a := range p.Addresses() {
		if !slices.Contains(addresses, a) {
			addresses = append(addresses, a)
		}
	}
	fmt.Fprintln(out, "this run finished, on each node:")
	for _, a := range addresses {
		done := strings.Join(p.Done(a), ", ")
		if done == "" {
			done = "nothing"
		}
		fmt.Fprintf(out, "  %s: %s\n", u.node(a), done)
	}
}

// carryOn says how a stopped upgrade carries on; fault when the check found one, which the lines above name.
func (u upgrading) carryOn(p upgrade.Progress, fault bool) {
	out := u.cmd.ErrOrStderr()
	if fault {
		fmt.Fprintf(out, "%s once that is fixed: it carries on from there\n", u.again)
		return
	}
	healthy := "the cluster is healthy"
	if step := p.Step(); step.Node != "" {
		healthy = u.node(step.Node) + " is healthy"
	}
	fmt.Fprintf(out, "%s: it carries on from there once %s\n", u.again, healthy)
}
