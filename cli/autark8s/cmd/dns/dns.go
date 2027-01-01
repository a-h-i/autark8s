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
	"github.com/a-h-i/autark8s/cli/internal/effects"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/project"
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
	zone := &cobra.Command{
		Use:   "zone",
		Short: "Say which zones the project's apps get names in, and what serves them",
	}
	zone.AddCommand(zoneAddCommand(), zoneRemoveCommand(), zoneListCommand())
	provider := &cobra.Command{
		Use:   "provider",
		Short: "Say which DNS providers the project uses, and with which credentials",
	}
	provider.AddCommand(providerAddCommand(), providerListCommand())
	cmd.AddCommand(infra, provider, zone)
	return cmd
}

func setCommand() *cobra.Command {
	var zone, provider, parent string
	cmd := &cobra.Command{
		Use:   "set",
		Short: "Set the project's domain, the provider that serves it and the zone it is delegated from",
		Long: "Sets `dns.infra` in `" + project.File + "`: `--zone` is the domain every cluster's names are under, `<cluster>.<zone>`, and `--provider` the entry of `dns.providers` that serves it. `--parent` is the zone above the domain that `cluster sync` delegates the domain's zone from, when it makes that zone: a parent that `dns.zones` lacks is added at the domain's provider. A flag you leave out keeps its value. A new provider is also written to the domain's entry in `dns.zones`, if it has one: a zone is at one provider.\n\n" +
			"It refuses a provider the project does not have, a zone that a cluster's `api_hostname` is not under, a change that leaves a cluster's `dns.writers` entry for a provider the cluster then writes to no zone of, and an app zone `<cluster>.<zone>` at another provider than the zone's. `--parent` is also refused when the provider's driver can't make zones. " +
			"It writes no cluster's files: it ends with the clusters to sync. " +
			"When the zone moves the ingest's address, it names every password the project has before it asks: the new address will be sent them.\n\n" +
			"In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`.",
		Example: "  autark8s dns infra set --zone infra.example.com\n" +
			"  autark8s dns infra set --provider main\n" +
			"  autark8s dns infra set --parent example.com\n" +
			"  autark8s dns infra set --zone infra.example.com --provider main --apply",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := refuseEmpty(cmd, "leave the flag out to keep what is set", "zone", "provider", "parent"); err != nil {
				return err
			}
			return set(cmd, zone, provider, parent)
		},
	}
	cmd.Flags().StringVar(&zone, "zone", "", "the domain the clusters' names are under, such as infra.example.com")
	cmd.Flags().StringVar(&provider, "provider", "", "the entry of dns.providers that serves the domain")
	cmd.Flags().StringVar(&parent, "parent", "", "the zone above the domain that it is delegated from, such as example.com")
	cmd.MarkFlagsOneRequired("zone", "provider", "parent")
	_ = cmd.RegisterFlagCompletionFunc("provider", completion.Value(completion.DNSProvider))
	_ = cmd.RegisterFlagCompletionFunc("parent", cobra.NoFileCompletions)
	interact.AddApply(cmd)
	return cmd
}

// refuseEmpty refuses a flag given with an empty value, saying what to do in its place.
func refuseEmpty(cmd *cobra.Command, instead string, flags ...string) error {
	for _, flag := range flags {
		if f := cmd.Flags().Lookup(flag); f.Changed && f.Value.String() == "" {
			return fmt.Errorf("--%s is empty: give a value, or %s", flag, instead)
		}
	}
	return nil
}

// set states dns.infra once the person agrees.
func set(cmd *cobra.Command, zone, provider, parent string) error {
	root, err := flags.ProjectRoot(cmd)
	if err != nil {
		return err
	}
	p := model.Open(root)
	settings, err := p.Settings()
	if err != nil {
		return err
	}
	change, err := settings.SetInfra(zone, provider, parent)
	if err != nil {
		return fmt.Errorf("%w\nnothing changed", err)
	}
	if change.Parent != change.WasParent || (parent != "" && change.Provider != change.WasProvider) {
		if err := checkMakesZones(cmd, settings, change.Zone, change.Provider); err != nil {
			return fmt.Errorf("%w\nnothing changed", err)
		}
	}
	report.Elsewhere(cmd.ErrOrStderr(), p)
	out := cmd.OutOrStdout()
	if !change.Changes() {
		fmt.Fprintf(out, "%s states that already\n", project.File)
		return nil
	}
	showInfra(cmd, change)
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

// showInfra prints a change of dns.infra.
func showInfra(cmd *cobra.Command, change model.InfraChange) {
	if change.ParentAdded {
		report.ParentAdded(cmd.OutOrStdout(), change.Parent, change.Provider)
	}
	show(cmd, "dns.infra.zone", change.WasZone, change.Zone)
	show(cmd, "dns.infra.provider", change.WasProvider, change.Provider)
	show(cmd, "dns.infra.parent", change.WasParent, change.Parent)
	if change.ZoneWasProvider != "" {
		show(cmd, "dns.zones."+change.Zone+".provider", change.ZoneWasProvider, change.Provider)
	}
	if line := effects.Resent(change.Resent); line != "" {
		fmt.Fprintln(cmd.OutOrStdout(), line)
	}
}

// show prints the change of one setting, if it changes.
func show(cmd *cobra.Command, key, was, is string) {
	switch {
	case was == is:
	case was == "":
		fmt.Fprintf(cmd.OutOrStdout(), "would set %s to %s\n", key, is)
	default:
		fmt.Fprintf(cmd.OutOrStdout(), "would set %s to %s, in place of %s\n", key, is, printable.Text(was))
	}
}
