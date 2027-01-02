// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/hostremoval"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// dropAnswer is the answer that drops a VM: no host's name starts with a dash.
const dropAnswer = "--destroy"

func removeCommand() *cobra.Command {
	var moves, destroys []string
	cmd := &cobra.Command{
		Use:   "remove <host>",
		Short: "Take a host that is gone for good out of the project",
		Long: "For a server that is off and never starts again with its disks, or a retired host whose VMs have all moved off. It changes the project only, and nothing on the server:\n\n" +
			"- in each `topology/clusters/<cluster>.yaml` that names the host, it takes the host out of `hosts`, gives each of its VMs the host you choose, or drops the VM, and adds that host to `hosts` when it is not there. A node pool left without nodes goes too. The rest of the file keeps its values and comments; its blank lines, line breaks and quotes may change\n" +
			"- it removes the host's VMs, disks and network from every cluster's OpenTofu state that holds them, also when the cluster's file no longer names the host\n" +
			"- it deletes `topology/hosts/<host>.yaml` and `ansible/inventory/host_vars/<host>.sops.yaml`, without decrypting it\n\n" +
			"Every VM on the host needs a decision: `--move <cluster>/<vm>=<host>`, or `--destroy <cluster>/<vm>`. In a terminal it asks for each VM you did not name; elsewhere it lists them and changes nothing. " +
			"A moved VM starts with new, empty disks: every disk on the host is lost.\n\n" +
			"It shows the moves, the drops and the lost disks, and asks whether the server is off for good. Without a terminal it changes nothing unless given `--apply`.\n\n" +
			"A host without VMs that still answers is removed all the same, with a warning: wipe a retired server first, since `host wipe` does not work once its file is gone.\n\n" +
			"It refuses a host that has VMs and still answers over SSH, and a move to a host that is not in the project, has no room for the VM, or has a VM of the same name, and moves that put a cluster on no vSwitch on two hosts. " +
			"It also refuses to leave a cluster with no host or no VM: move one of its VMs to another host. " +
			"Dropping a cluster's last control plane while it keeps another VM is allowed: `cluster sync` then fails until its file has a control plane again.\n\n" +
			"A run that was cut short is finished by the same command. It builds nothing: " + hostremoval.Runbook + " has the steps that bring each cluster it changed back. It reads the state of every cluster of the project first, so it needs your age key, and stops at one it can't read.",
		Example: "  autark8s host remove epyc-7502\n" +
			"  autark8s host remove xeon-e3-1275v6 --move ci/ci-cp-1=xeon-w2145 --destroy ci/ci-services",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completion.Names(completion.Host),
		RunE: func(cmd *cobra.Command, args []string) error {
			choices, err := parseChoices(moves, destroys)
			if err != nil {
				return err
			}
			env, err := flags.ProjectEnv(cmd)
			if err != nil {
				return err
			}
			return removeHost(cmd, env, args[0], choices)
		},
	}
	interact.AddApply(cmd)
	cmd.Flags().StringArrayVar(&moves, "move", nil, "a VM of the host and the host it moves to, as <cluster>/<vm>=<host>; repeat it for each VM")
	cmd.Flags().StringArrayVar(&destroys, "destroy", nil, "a VM of the host to drop, as <cluster>/<vm>; repeat it for each VM")
	for flag, complete := range map[string]cobra.CompletionFunc{"move": completion.Move, "destroy": completion.VM} {
		if err := cmd.RegisterFlagCompletionFunc(flag, complete); err != nil {
			panic(err)
		}
	}
	return cmd
}

func parseChoices(moves, destroys []string) ([]hostremoval.Choice, error) {
	var choices []hostremoval.Choice
	for _, text := range moves {
		c, err := hostremoval.ParseMove(text)
		if err != nil {
			return nil, err
		}
		choices = append(choices, c)
	}
	for _, text := range destroys {
		c, err := hostremoval.ParseDestroy(text)
		if err != nil {
			return nil, err
		}
		choices = append(choices, c)
	}
	return choices, nil
}

func removeHost(cmd *cobra.Command, env tool.Env, host string, choices []hostremoval.Choice) error {
	ctx, out, session := cmd.Context(), cmd.OutOrStdout(), interact.New(cmd)
	p := model.Open(env.Root())
	seen, err := hostremoval.Look(ctx, env, p, host, choices...)
	if err != nil {
		return err
	}
	if choices, err = askForTheRest(session, seen, choices); err != nil {
		return err
	}
	plan, err := seen.Decide(choices)
	if err != nil {
		return err
	}
	if err := plan.CheckRoom(ctx, env); err != nil {
		return err
	}
	report.Elsewhere(cmd.ErrOrStderr(), p)
	hasVMs := len(seen.VMs()) > 0
	show(out, env.Root(), plan, seen, hasVMs)
	question := "take " + host + " out of the project?"
	if hasVMs {
		question = "is " + host + " off for good, and may it leave the project?"
	}
	yes, err := session.Confirm(question, "nothing changed")
	if err != nil || !yes {
		return err
	}
	if err := plan.Run(ctx, env.Root(), out); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s is out of the project: go on as %s says for each cluster whose file or state changed, in an interrupted run too; a host may need `autark8s host configure` before a sync\n", host, hostremoval.Runbook)
	return nil
}

// askForTheRest asks where each VM without a choice goes, and refuses an answer the removal can't take.
func askForTheRest(session *interact.Session, seen hostremoval.Seen, choices []hostremoval.Choice) ([]hostremoval.Choice, error) {
	left, err := seen.Undecided(choices)
	if err != nil {
		return nil, err
	}
	others := slices.DeleteFunc(slices.Clone(seen.Hosts), func(h string) bool { return h == seen.Host })
	answers := make([]string, len(left))
	decided := func() []hostremoval.Choice {
		all := slices.Clone(choices)
		for i, answer := range answers {
			if answer != "" {
				all = append(all, choice(left[i], answer))
			}
		}
		return all
	}
	var values []interact.Value
	for i, vm := range left {
		v := interact.Arg(vm.String(), fmt.Sprintf("where does %s go: %s to drop it", vm, strings.Join(append(slices.Clone(others), "or "+dropAnswer), ", ")), &answers[i])
		v.Name = fmt.Sprintf("--move %s=<host> or --destroy %s", vm, vm)
		v.Check = func(answer string) error {
			_, err := seen.Undecided(append(decided(), choice(vm, answer)))
			return err
		}
		values = append(values, v)
	}
	if err := session.Fill(values, nil); err != nil {
		return nil, err
	}
	return decided(), nil
}

func choice(vm hostremoval.VM, answer string) hostremoval.Choice {
	if answer == dropAnswer {
		return hostremoval.Choice{VM: vm}
	}
	return hostremoval.Choice{VM: vm, To: answer}
}

// show prints what the plan does, cluster by cluster, then the files and, for a host with VMs, what happens if it starts again.
func show(out io.Writer, root string, plan hostremoval.Plan, seen hostremoval.Seen, hasVMs bool) {
	for _, c := range plan.Done {
		if c.To == "" {
			fmt.Fprintf(out, "%s is not in its cluster's file: nothing to drop\n", c.VM)
		} else {
			fmt.Fprintf(out, "%s is on %s already\n", c.VM, c.To)
		}
	}
	for _, c := range plan.Clusters {
		file := topology.ClusterFile("", c.Cluster)
		fmt.Fprintf(out, "%s:\n", c.Cluster)
		for _, m := range c.Moves {
			fmt.Fprintf(out, "  %s moves to %s, with new, empty disks\n", m.VM, m.To)
		}
		for _, vm := range c.Drops {
			fmt.Fprintf(out, "  %s is dropped\n", vm)
		}
		for _, disk := range c.Disks {
			fmt.Fprintf(out, "  lost: %s\n", disk)
		}
		if c.NoControlPlane {
			fmt.Fprintf(out, "  %s has no control plane left: it can't be synced until %s has one again\n", c.Cluster, file)
		}
		if c.Unheld != "" {
			fmt.Fprintf(out, "  %s\n", c.Unheld)
		}
		if c.Forgotten > 0 {
			fmt.Fprintf(out, "  would remove %s from the OpenTofu state: %d objects\n", plan.Host, c.Forgotten)
		}
		if c.EditsFile {
			fmt.Fprintf(out, "  would change %s\n", file)
		}
	}
	for _, file := range plan.Files() {
		if _, err := os.Lstat(filepath.Join(root, file)); errors.Is(err, os.ErrNotExist) {
			continue
		}
		fmt.Fprintf(out, "would delete %s\n", file)
	}
	if warning := seen.Warning(); warning != "" {
		fmt.Fprintln(out, warning)
	}
	if hasVMs {
		fmt.Fprintf(out, "no SSH sign-in to %s at %s. Go on only if the server is off for good: if it starts again, its old VMs run beside the new ones with the same names and addresses, "+
			"an old control plane can split its cluster, and `cluster sync` does not see it. Never start it or unlock its disks again\n", seen.Host, seen.Address)
	}
}
