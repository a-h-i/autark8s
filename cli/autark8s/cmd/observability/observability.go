// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package observability holds the commands that state where the project's telemetry goes.
package observability

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/model"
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
			"A cluster runs Alloy when its topology file lists what it sends in `telemetry.signals`, as `autark8s cluster add` writes it. The ingest's own cluster runs it with the local writer. Any other runs it with the remote writer and its credential file, `controllers/" + entail.CredentialFile + "`. A cluster whose own kustomization lists Alloy is left as it is.\n\n" +
			"With `--cluster`, the command makes the password of every cluster that sends and has none, and of the hosts, and brings each into the list of users the ingest accepts. With `--url` alone you make them, and a cluster runs no Alloy until then. No password is printed.\n\n" +
			"When the address is new, it names every password the project has before it asks: the new address will be sent them.\n\n" +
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
	env, err := flags.ProjectEnv(cmd)
	if err != nil {
		return err
	}
	root, out := env.Root(), cmd.OutOrStdout()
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
	from, was, is := ingest.From, ingest.Was, ingest.Is
	report.Elsewhere(cmd.ErrOrStderr(), p)
	clusters, shared, err := plan(cmd, env, to)
	if err != nil {
		return err
	}
	writers, err := entail.ForWriters(cmd.Context(), env, to)
	if err != nil {
		return err
	}
	// Every cluster's plan has the periods of all, and the notes on its own.
	said := map[string]bool{}
	for _, c := range clusters {
		for _, line := range report.Retention(c.files.Retention) {
			if !said[line] {
				fmt.Fprintln(out, line)
			}
			said[line] = true
		}
	}
	paths := changed(clusters, shared, writers)
	if from == to && len(paths) == 0 {
		fmt.Fprintf(out, "%s states %s already, and every cluster's files follow it\n", project.File, describe(to, is))
		return left(cmd, root, to, clusters)
	}
	fmt.Fprintf(out, "the project sends its telemetry to: %s\nit would send it to:                 %s\n", describe(from, was), describe(to, is))
	if from != to {
		fmt.Fprintf(out, "would change %s\n", project.File)
	}
	for _, line := range paths {
		fmt.Fprintln(out, "would "+line)
	}
	resent := shared.Resent
	if to.Stated() && was != is {
		if resent, err = entail.ResentTo(root, to, is); err != nil {
			return err
		}
	}
	if line := report.Resent(resent); line != "" {
		fmt.Fprintln(out, line)
	}
	for _, line := range report.Passwords(writers.Passwords) {
		fmt.Fprintln(out, line)
	}
	// Every cluster's plan has all of the ingest's tenants.
	if len(clusters) > 0 {
		for _, line := range report.Tenants(clusters[0].files.Tenants) {
			fmt.Fprintln(out, line)
		}
	}
	yes, err := interact.New(cmd).Confirm("make these changes?", "nothing changed")
	if err != nil || !yes {
		return err
	}
	for _, files := range append([]entail.Plan{shared, writers}, plans(clusters)...) {
		if err := files.Check(); err != nil {
			return err
		}
	}
	if from != to {
		if err := settings.Save(); err != nil {
			return err
		}
		fmt.Fprintf(out, "changed %s\n", project.File)
	}
	if err := shared.Write(cmd.Context(), env); err != nil {
		return err
	}
	report.Plan(out, shared)
	if err := writers.Write(cmd.Context(), env); err != nil {
		return err
	}
	report.Plan(out, writers)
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
	return left(cmd, root, to, clusters)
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
		var files entail.Plan
		c, err := dns.Read(cmd.Context(), env, e.Cluster)
		if err == nil {
			files, err = entail.ForIngest(env.Root(), e.Cluster, c.Bridge(), to)
		}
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

func plans(clusters []clusterPlan) []entail.Plan {
	var out []entail.Plan
	for _, c := range clusters {
		out = append(out, c.files)
	}
	return out
}

// changed lists each change once: every cluster's plan has the shared settings, and its own credential as writers has it.
func changed(clusters []clusterPlan, shared, writers entail.Plan) []string {
	var lines []string
	for _, p := range append([]entail.Plan{shared, writers}, plans(clusters)...) {
		for _, c := range p.Changes {
			if line := string(c.Action) + " " + c.Path; !slices.Contains(lines, line) {
				lines = append(lines, line)
			}
		}
	}
	return lines
}

// describe is the ingest for a person: its address and its cluster.
func describe(i project.Ingest, address string) string {
	name := topology.Printable(i.Cluster)
	switch {
	case !i.Stated():
		return "nowhere"
	case i.Cluster == "":
		return address + ", outside the project"
	}
	if address == "" {
		return "the cluster " + name
	}
	return topology.Printable(address) + ", the cluster " + name
}

// left says what the ingest leaves for a person.
func left(cmd *cobra.Command, root string, to project.Ingest, clusters []clusterPlan) error {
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
		password, _, err := project.MissingHostsPassword(root)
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
		for _, c := range clusters {
			lgtm, err := project.RunsLGTM(root, c.name)
			if err != nil {
				return err
			}
			c.files.Alloy.NoCluster, c.files.Alloy.NoLGTM = "", false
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
