// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package observability holds the commands that state where the project's telemetry goes.
package observability

import (
	"errors"
	"slices"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/planrun"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/declare"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Command is the observability command with its subcommands.
func Command() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "observability",
		Short: "Say where the project's telemetry and its alerts go",
	}
	cmd.AddCommand(setCommand(), unsetCommand(), slackCommand(), retentionCommand())
	return cmd
}

func setCommand() *cobra.Command {
	var ingest project.Ingest
	cmd := &cobra.Command{
		Use:   "set",
		Short: "Send the project's telemetry to a cluster of it, or to an address",
		Long: "Sets `observability.ingest` in `" + project.File + "`, where every host and cluster of the project sends its metrics, logs and traces. It changes nothing else: it ends with the syncs that write what follows from it, in their order. Push once all of them have run, and configure the hosts last.\n\n" +
			"`--cluster` names the cluster of the project that is the ingest; it need not exist yet. Its address is `https://<cluster>.<dns.infra.zone>`, unless `--url` gives another. `--url` alone is an ingest outside the project, or an LGTM that is not the platform's. " +
			"The command states the whole ingest: a `--url` you leave out is taken out.\n\n" +
			"`autark8s cluster sync <cluster>` of the ingest's cluster then adds LGTM to it, or names what LGTM waits for, and makes the password of the hosts when they have none. The sync of every other cluster that states signals adds its Alloy and makes its password. With `--url` alone you make the passwords, and a cluster runs no Alloy until then.\n\n" +
			"When the address is new, the command names every password the project has before it asks: the new address will be sent them. It warns when `selfsigned` is the default issuer of the cluster that becomes the ingest. It names each cluster that states no signals, and so sends nothing.\n\n" +
			"It changes nothing when a cluster would lose an Alloy that its own kustomization adds to. " +
			"In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`.",
		Example: "  autark8s observability set --cluster observability\n" +
			"  autark8s observability set --cluster mon --url https://observability.infra.example.com\n" +
			"  autark8s observability set --url https://telemetry.example.com",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := ingest.Check(); err != nil {
				return err
			}
			if !ingest.Stated() {
				return errors.New("give the ingest with --cluster, --url or both; `autark8s observability unset` drops it")
			}
			return change(cmd, ingest)
		},
	}
	cmd.Flags().StringVar(&ingest.Cluster, "cluster", "", "the cluster of the project that is the ingest")
	cmd.Flags().StringVar(&ingest.URL, "url", "", "the ingest's address, https://<host>[/<path>]; with --cluster, in place of the cluster's own name")
	cmd.MarkFlagsOneRequired("cluster", "url")
	_ = cmd.RegisterFlagCompletionFunc("cluster", completion.Names(completion.Cluster))
	interact.AddApply(cmd)
	return cmd
}

func unsetCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "unset",
		Short: "Stop sending the project's telemetry",
		Long: "Takes `observability.ingest` out of `" + project.File + "`, and changes nothing else. All sending stops in stages: `autark8s cluster sync <cluster>` takes Alloy out of what a cluster applies, and a host goes on sending until you run `autark8s host configure` on it. The command ends with both, in their order. The passwords stay in the project, so stating the ingest again brings each cluster back as it was.\n\n" +
			"It changes nothing while a cluster needs Alloy or the ingest's name, and says what to take out first: an addition of the cluster's own to Alloy, Alloy in the cluster's own kustomization, or LGTM.\n\n" +
			"In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`.",
		Example: "  autark8s observability unset",
		Args:    cobra.NoArgs,
		RunE:    func(cmd *cobra.Command, _ []string) error { return change(cmd, project.Ingest{}) },
	}
	interact.AddApply(cmd)
	return cmd
}

// change states the ingest, or that there is none for the zero value, and nothing that follows from it.
func change(cmd *cobra.Command, to project.Ingest) error {
	root, err := flags.ProjectRoot(cmd)
	if err != nil {
		return err
	}
	p := model.Open(root)
	settings, err := p.Settings()
	if err != nil {
		return err
	}
	var ingest model.IngestChange
	if to.Stated() {
		ingest, err = settings.SetIngest(to)
	} else {
		ingest, err = settings.UnsetIngest()
	}
	if err != nil {
		return err
	}
	use := declare.IngestUse{Root: root, Ingest: to}
	if use.Clusters, err = clustersToSync(p); err != nil {
		return err
	}
	if use.Issuer, err = defaultIssuer(p, to.Cluster); err != nil {
		return err
	}
	if use.Hosts, err = p.Hosts(); err != nil {
		return err
	}
	var resent model.Resent
	if to.Stated() && ingest.Was != ingest.Is {
		if resent, err = p.ResentTo(to, ingest.Is); err != nil {
			return err
		}
	}
	next, err := declare.IngestNext(ingest.From, use)
	if err != nil {
		return err
	}
	part := declare.Ingest(settings, ingest, use, resent, func(s model.Saved) { report.Saved(cmd.OutOrStdout(), root, s) })
	return planrun.Declared(cmd, p, "the project", part, next...)
}

// clustersToSync are the clusters on Flux, with what they send.
func clustersToSync(p *model.Project) ([]topology.Cluster, error) {
	names, err := p.OnFlux()
	if err != nil {
		return nil, err
	}
	var clusters []topology.Cluster
	var refused []error
	for _, name := range names {
		stated, err := sends(p, name)
		if err != nil {
			refused = append(refused, err)
			continue
		}
		clusters = append(clusters, stated)
	}
	return clusters, errors.Join(refused...)
}

// defaultIssuer is the default certificate issuer that the cluster's topology file states, or "" for a cluster without a file.
func defaultIssuer(p *model.Project, cluster string) (string, error) {
	names, err := p.Clusters()
	if err != nil || !slices.Contains(names, cluster) {
		return "", err
	}
	c, err := p.Cluster(cluster)
	if err != nil {
		return "", err
	}
	stated, err := c.Read("certificates")
	if err != nil {
		return "", err
	}
	return stated.ClusterIssuer()
}

func sends(p *model.Project, cluster string) (topology.Cluster, error) {
	c, err := p.Cluster(cluster)
	if err != nil {
		return topology.Cluster{}, err
	}
	return c.Read("telemetry")
}
