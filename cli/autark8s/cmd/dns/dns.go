// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package dns holds the commands that state the project's DNS.
package dns

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Command is the dns command with its subcommands.
func Command() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "dns",
		Short: "Say what serves the project's DNS",
	}
	infra := &cobra.Command{
		Use:   "infra",
		Short: "Say which domain the clusters' names are under, and what serves it",
	}
	infra.AddCommand(setCommand())
	cmd.AddCommand(infra)
	return cmd
}

func setCommand() *cobra.Command {
	var zone, provider string
	cmd := &cobra.Command{
		Use:   "set",
		Short: "Set the project's domain and the provider that serves it",
		Long: "Sets `dns.infra` in `" + project.File + "`: `--zone` is the domain every cluster's names are under, `<cluster>.<zone>`, and `--provider` the entry of `dns.providers` that serves it. A flag you leave out keeps its value.\n\n" +
			"It refuses a provider the project does not have, a zone that a cluster's `api_hostname` is not under, a change that leaves a cluster's `dns.writers` entry for a provider the cluster then writes to no zone of, and an app zone `<cluster>.<zone>` at another provider than the zone's. " +
			"It writes no cluster's files: it ends with the clusters to sync. " +
			"When the zone moves the ingest's address, it names every password the project has before it asks: the new address will be sent them.\n\n" +
			"In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`.",
		Example: "  autark8s dns infra set --zone infra.example.com\n" +
			"  autark8s dns infra set --provider main\n" +
			"  autark8s dns infra set --zone infra.example.com --provider main --apply",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			for _, flag := range []string{"zone", "provider"} {
				if f := cmd.Flags().Lookup(flag); f.Changed && f.Value.String() == "" {
					return fmt.Errorf("--%s is empty: give a value, or leave the flag out to keep what is set", flag)
				}
			}
			return set(cmd, zone, provider)
		},
	}
	cmd.Flags().StringVar(&zone, "zone", "", "the domain the clusters' names are under, such as infra.example.com")
	cmd.Flags().StringVar(&provider, "provider", "", "the entry of dns.providers that serves the domain")
	cmd.MarkFlagsOneRequired("zone", "provider")
	_ = cmd.RegisterFlagCompletionFunc("provider", completion.Value(completion.DNSProvider))
	interact.AddApply(cmd)
	return cmd
}

// set states dns.infra once the person agrees.
func set(cmd *cobra.Command, zone, provider string) error {
	root, err := flags.ProjectRoot(cmd)
	if err != nil {
		return err
	}
	p := model.Open(root)
	settings, err := p.Settings()
	if err != nil {
		return err
	}
	change, err := settings.SetInfra(zone, provider)
	if err != nil {
		return fmt.Errorf("%w\nnothing changed", err)
	}
	report.Elsewhere(cmd.ErrOrStderr(), p)
	out := cmd.OutOrStdout()
	if !change.Changes() {
		fmt.Fprintf(out, "%s states that already\n", project.File)
		return nil
	}
	show(cmd, "dns.infra.zone", change.WasZone, change.Zone)
	show(cmd, "dns.infra.provider", change.WasProvider, change.Provider)
	if err := warnResent(cmd, root, change); err != nil {
		return err
	}
	yes, err := interact.New(cmd).Confirm("write this to "+project.File+"?", "nothing changed")
	if err != nil || !yes {
		return err
	}
	if err := settings.Save(); err != nil {
		return err
	}
	fmt.Fprintf(out, "changed %s\n", project.File)
	for _, cluster := range change.Clusters {
		fmt.Fprintf(out, "next: `autark8s cluster sync %s`\n", cluster)
	}
	return nil
}

// warnResent names the passwords that a moved ingest address will be sent.
func warnResent(cmd *cobra.Command, root string, change model.InfraChange) error {
	if change.IngestMovedTo == "" {
		return nil
	}
	resent, err := entail.ResentTo(root, change.Ingest, change.IngestMovedTo)
	if line := report.Resent(resent); line != "" {
		fmt.Fprintln(cmd.OutOrStdout(), line)
	}
	return err
}

// show prints the change of one setting, if it changes.
func show(cmd *cobra.Command, key, was, is string) {
	switch {
	case was == is:
	case was == "":
		fmt.Fprintf(cmd.OutOrStdout(), "would set %s to %s\n", key, is)
	default:
		fmt.Fprintf(cmd.OutOrStdout(), "would set %s to %s, in place of %s\n", key, is, topology.Printable(was))
	}
}
