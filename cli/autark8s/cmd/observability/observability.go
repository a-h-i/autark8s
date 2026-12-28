// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package observability holds the commands that state where the project's telemetry goes.
package observability

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Command is the observability command with its subcommands.
func Command() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "observability",
		Short: "Say where the project's telemetry goes",
	}
	cmd.AddCommand(setCommand(), unsetCommand())
	return cmd
}

func setCommand() *cobra.Command {
	var ingest project.Ingest
	cmd := &cobra.Command{
		Use:   "set",
		Short: "Send the project's telemetry to a cluster of it, or to an address",
		Long: "Sets `observability.ingest` in `" + project.File + "`, where every host and cluster of the project sends its metrics, logs and traces, and writes the files of every cluster that follow from it, as `autark8s cluster sync <cluster> --files-only` does.\n\n" +
			"`--cluster` names the cluster of the project that is the ingest; it need not exist yet. Its address is `https://<cluster>.<dns.infra.zone>`, unless `--url` gives another. `--url` alone is an ingest outside the project. " +
			"The command states the whole ingest: a `--url` you leave out is taken out.\n\n" +
			"A cluster runs Alloy when its topology file lists what it sends in `telemetry.signals`, as `autark8s cluster add` writes it. The ingest's own cluster runs it with the local writer. Any other runs it with the remote writer once it has its credential file, `controllers/" + entail.CredentialFile + "`, and runs none until then. A cluster whose own kustomization lists Alloy is left as it is.\n\n" +
			"It stops before it changes a file when a cluster would lose an Alloy that its own kustomization adds to. " +
			"In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. It ends with what is left for you.",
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
		Long: "Takes `observability.ingest` out of `" + project.File + "`, and Alloy with its credential out of what every cluster applies. The credential files stay in the project, so stating the ingest again brings each cluster back as it was.\n\n" +
			"It stops before it changes a file while a cluster needs Alloy or the ingest's name, and says what to take out first: an addition of the cluster's own to Alloy, Alloy in the cluster's own kustomization, or LGTM. " +
			"It changes no host: one that sends goes on sending until you run `autark8s host configure` on it, which stops its Alloy. The hosts' password stays in the project too.\n\n" +
			"In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`.",
		Example: "  autark8s observability unset",
		Args:    cobra.NoArgs,
		RunE:    func(cmd *cobra.Command, _ []string) error { return change(cmd, project.Ingest{}) },
	}
	interact.AddApply(cmd)
	return cmd
}

// clusterPlan is a cluster on Flux, with its DNS providers and the files the new ingest entails for it.
type clusterPlan struct {
	name  string
	dns   []entail.DNSProvider
	files entail.Plan
}

// change states the ingest, or drops it for the zero value, and brings every cluster's files in line with it.
func change(cmd *cobra.Command, to project.Ingest) error {
	defer interact.Interruptible(cmd)()
	env, err := flags.ProjectEnv(cmd)
	if err != nil {
		return err
	}
	root, out := env.Root(), cmd.OutOrStdout()
	from, err := project.ReadIngest(root)
	if err != nil {
		return err
	}
	settings, err := project.ReadDNS(root)
	if err != nil {
		return err
	}
	was, _ := from.Address(settings.Infra.Zone) // no address without the zone, which the change may be the way out of
	is, err := to.Address(settings.Infra.Zone)
	if err != nil {
		return err
	}
	clusters, shared, err := plan(cmd, env, to)
	if err != nil {
		return err
	}
	paths := changed(clusters, shared)
	if from == to && len(paths) == 0 {
		fmt.Fprintf(out, "%s states %s already, and every cluster's files follow it\n", project.File, describe(to, is))
		return left(cmd, root, to, clusters, false)
	}
	fmt.Fprintf(out, "the project sends its telemetry to: %s\nit would send it to:                 %s\n", describe(from, was), describe(to, is))
	if from != to {
		fmt.Fprintf(out, "would change %s\n", project.File)
	}
	for _, line := range paths {
		fmt.Fprintln(out, "would "+line)
	}
	yes, err := interact.New(cmd).Confirm("make these changes?", "nothing changed")
	if err != nil || !yes {
		return err
	}
	if from != to {
		if err := project.SetIngest(root, to); err != nil {
			return err
		}
		fmt.Fprintf(out, "changed %s\n", project.File)
	}
	if err := shared.Write(cmd.Context(), env); err != nil {
		return err
	}
	report.Plan(out, shared)
	for _, c := range clusters {
		files, err := entail.For(root, c.name, c.dns)
		if err != nil {
			return err
		}
		if err := files.Write(cmd.Context(), env); err != nil {
			return err
		}
		report.Plan(out, files)
	}
	fmt.Fprintln(out, "commit and push these files: Flux applies them")
	return left(cmd, root, to, clusters, from.Stated() && was != is)
}

// plan is what the ingest changes in every cluster on Flux and in the shared settings. It reports every cluster that stops it.
func plan(cmd *cobra.Command, env tool.Env, to project.Ingest) ([]clusterPlan, entail.Plan, error) {
	entries, err := topology.EntryFiles(env.Root())
	if err != nil {
		return nil, entail.Plan{}, err
	}
	var clusters []clusterPlan
	var stops []string
	for _, e := range entries {
		if _, err := os.Stat(topology.ClusterFile(env.Root(), e.Cluster)); errors.Is(err, os.ErrNotExist) {
			continue
		}
		c, err := dns.Read(cmd.Context(), env, e.Cluster)
		if err != nil {
			return nil, entail.Plan{}, err
		}
		files, err := entail.ForIngest(env.Root(), e.Cluster, c.Bridge(), to)
		if err != nil {
			if !slices.Contains(stops, err.Error()) {
				stops = append(stops, err.Error())
			}
			continue
		}
		clusters = append(clusters, clusterPlan{e.Cluster, c.Bridge(), files})
	}
	if len(stops) > 0 {
		return nil, entail.Plan{}, errors.New(strings.Join(stops, "\n") + "\nnothing changed")
	}
	shared, err := entail.ForSettings(env.Root(), to)
	return clusters, shared, err
}

// changed lists each change once: every cluster's plan has the shared settings.
func changed(clusters []clusterPlan, shared entail.Plan) []string {
	var lines []string
	for _, p := range append([]clusterPlan{{files: shared}}, clusters...) {
		for _, c := range p.files.Changes {
			if line := string(c.Action) + " " + c.Path; !slices.Contains(lines, line) {
				lines = append(lines, line)
			}
		}
	}
	return lines
}

// describe is the ingest for a person: its address and its cluster.
func describe(i project.Ingest, address string) string {
	switch {
	case !i.Stated():
		return "nowhere"
	case i.Cluster == "":
		return address + ", outside the project"
	}
	if address == "" {
		return "the cluster " + i.Cluster
	}
	return address + ", the cluster " + i.Cluster
}

// credentials are the credential files of the clusters that are not the ingest.
func credentials(root string, to project.Ingest, clusters []clusterPlan) []string {
	var files []string
	for _, c := range clusters {
		file := path.Join("kubernetes", c.name, "controllers", entail.CredentialFile)
		if _, err := os.Stat(filepath.Join(root, file)); err == nil && c.name != to.Cluster {
			files = append(files, file)
		}
	}
	return files
}

// left says what the ingest leaves for a person; moved says that its address is another than before.
func left(cmd *cobra.Command, root string, to project.Ingest, clusters []clusterPlan, moved bool) error {
	hosts, err := topology.Hosts(root)
	if err != nil {
		return err
	}
	var next []string
	configure := "autark8s host configure " + strings.Join(hosts, " ")
	if len(hosts) == 0 {
		configure = "autark8s host configure <host>, once you have one"
	}
	if !to.Stated() {
		if len(hosts) == 0 {
			return nil
		}
		next = append(next, "configure the hosts, which go on sending until then: "+configure)
	} else {
		password, err := project.MissingHostsPassword(root)
		if err != nil {
			return err
		}
		if password != "" {
			next = append(next, password)
		}
		next = append(next, "configure the hosts, which send there from then on: "+configure)
		if to.Cluster != "" {
			if _, err := os.Stat(topology.ClusterFile(root, to.Cluster)); errors.Is(err, os.ErrNotExist) {
				next = append(next, report.NoIngestCluster(to.Cluster))
			}
		}
		if files := credentials(root, to, clusters); moved && len(files) > 0 {
			next = append(next, "the address is another, and these credentials were made for the old one; if the new one uses another, replace it with `sops edit`: "+strings.Join(files, ", "))
		}
		for _, c := range clusters {
			lgtm, err := project.RunsLGTM(root, c.name)
			if err != nil {
				return err
			}
			c.files.Alloy.NoCluster = ""
			next = append(next, report.Alloy(c.name, c.files.Alloy)...)
			switch {
			case lgtm && c.name != to.Cluster:
				next = append(next, fmt.Sprintf("%s still runs LGTM, under the new address, and is not the ingest: take lgtm out of kubernetes/%s/apps/kustomization.yaml when you no longer need it", c.name, c.name))
			case !lgtm && c.name == to.Cluster:
				next = append(next, fmt.Sprintf("add LGTM to %s, which receives the telemetry: autark8s cluster component add %s app:lgtm", c.name, c.name))
			}
		}
	}
	fmt.Fprintln(cmd.OutOrStdout(), "left for you:")
	for _, line := range next {
		fmt.Fprintln(cmd.OutOrStdout(), "  "+line)
	}
	return nil
}
