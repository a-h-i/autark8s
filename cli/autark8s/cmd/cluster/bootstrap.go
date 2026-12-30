// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/access"
	"github.com/a-h-i/autark8s/cli/internal/bootstrap"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/runtimedir"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func bootstrapCommand() *cobra.Command {
	var only string
	cmd := &cobra.Command{
		Use:   "bootstrap <cluster>",
		Short: "Install what a new cluster needs before Flux can run, and hand it to Flux",
		Long: "Installs, in this order, what Flux can't install itself:\n\n" +
			"- `cni`: Cilium, then waits until every node is Ready;\n" +
			"- `security`: the cluster's security policies, which give pods DNS and the API server under default deny;\n" +
			"- `flux`: the Flux Operator, Flux's Secrets and the FluxInstance, which syncs the cluster from `repo.url` in `autark8s.yaml`.\n\n" +
			"All of it is built from the files Flux applies, at the platform release `kubernetes/<cluster>/<cluster>.autark8s.yaml` pins, verified and pulled once into your cache. " +
			"A phase leaves alone what Flux manages already, so the command can run again. `--only security` is the exception: it always applies the policies, for a cluster whose DNS or API server access is cut off, so that Flux can't apply the fix.\n\n" +
			"Flux checks the repository's host with the SSH host keys of `repo.known_hosts`, or, for github.com without any, with GitHub's keys from this release. " +
			"For another host without a key the command stops before it reaches the cluster: `autark8s repo host-keys` fetches them. The keys are added to the Secret `flux-system`, whose other keys stay.\n\n" +
			"In a terminal it shows what it would do and asks; elsewhere it changes nothing without `--apply`. It needs your age key, and waits up to 5 minutes for the cluster's API.",
		Example:           "  autark8s cluster bootstrap ci\n  autark8s cluster bootstrap ci --only security --apply",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completion.Names(completion.Cluster),
		RunE: func(cmd *cobra.Command, args []string) error {
			phases := bootstrap.Phases
			if cmd.Flags().Changed("only") {
				phase, err := bootstrap.ParsePhase(only)
				if err != nil {
					return fmt.Errorf("--only: %w", err)
				}
				phases = []bootstrap.Phase{phase}
			}
			cluster, err := clusterName(cmd, args)
			if err != nil {
				return err
			}
			env, stated, err := take(cmd, cluster, reaching...)
			if err != nil {
				return err
			}
			return bootstrapCluster(cmd, env, stated, phases)
		},
	}
	interact.AddApply(cmd)
	cmd.Flags().StringVar(&only, "only", "", "run one phase: cni, security or flux")
	_ = cmd.RegisterFlagCompletionFunc("only", completion.Words(bootstrap.Phases...))
	return cmd
}

func bootstrapCluster(cmd *cobra.Command, env tool.Env, c topology.Cluster, phases []bootstrap.Phase) error {
	cluster := c.Name
	ctx, out, errOut := cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr()
	work, remove, err := runtimedir.Private(ctx, env, cluster)
	if err != nil {
		return err
	}
	defer remove()
	b, err := bootstrap.Build(ctx, env, release.GitHub{}, c, phases, work)
	if err != nil {
		return err
	}
	kubeconfig, err := access.Kubeconfig(ctx, env, c, work, proxyWait(errOut))
	if err != nil {
		return err
	}
	api, err := bootstrap.Connect(ctx, env, kubeconfig, errOut)
	if err != nil {
		return err
	}
	plan, err := b.Plan(ctx, api)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "would bootstrap %s:\n", cluster)
	for _, step := range plan.Steps {
		fmt.Fprintf(out, "  %s\n", step)
	}
	if len(b.KnownHosts) > 0 {
		fmt.Fprintln(out, "  the SSH host keys Flux gets:")
	}
	for _, h := range b.KnownHosts {
		fmt.Fprintf(out, "    %s\n", h)
	}

	yes, err := interact.New(cmd).Confirm("bootstrap "+cluster+"?", "nothing changed")
	if err != nil || !yes {
		return err
	}
	return b.Install(ctx, api, plan, out)
}
