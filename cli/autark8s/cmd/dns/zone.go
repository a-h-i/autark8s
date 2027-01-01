// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func zoneAddCommand() *cobra.Command {
	var zone project.DNSZone
	cmd := &cobra.Command{
		Use:   "add <zone>",
		Short: "Add a zone that clusters can name their apps in",
		Long: "Adds `<zone>` to `dns.zones` in `" + project.File + "`, served by the entry of `dns.providers` that `--provider` names. A project with one provider needs no `--provider`; with several, a terminal asks for it.\n\n" +
			"A zone without `--parent` exists at the provider already. With `--parent`, `cluster sync` makes the zone and delegates it from the parent, for a cluster that names it in `dns.app_zones`. " +
			"A parent that `dns.zones` lacks is added at the same provider, and is taken to exist there.\n\n" +
			"It refuses a provider the project does not have, a zone that is stated with another provider or parent, a parent that is not above the zone, and `--parent` when the provider's driver can't make zones.\n\n" +
			"In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`.",
		Example: "  autark8s dns zone add example.com --provider main\n" +
			"  autark8s dns zone add apps.example.com --provider main --parent example.com --apply",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := refuseEmpty(cmd, "leave the flag out", "provider", "parent"); err != nil {
				return err
			}
			return addZone(cmd, args[0], zone)
		},
	}
	cmd.Flags().StringVar(&zone.Provider, "provider", "", "the entry of dns.providers that serves the zone; needed when the project has several")
	cmd.Flags().StringVar(&zone.Parent, "parent", "", "the zone above it that sync delegates it from, such as example.com")
	_ = cmd.RegisterFlagCompletionFunc("provider", completion.Value(completion.DNSProvider))
	_ = cmd.RegisterFlagCompletionFunc("parent", cobra.NoFileCompletions)
	interact.AddApply(cmd)
	return cmd
}

// addZone states the zone once the person agrees.
func addZone(cmd *cobra.Command, name string, zone project.DNSZone) error {
	root, err := flags.ProjectRoot(cmd)
	if err != nil {
		return err
	}
	p := model.Open(root)
	settings, err := p.Settings()
	if err != nil {
		return err
	}
	session := interact.New(cmd)
	if has := settings.DNSProviders(); zone.Provider == "" && len(has) > 1 {
		list := topology.Printable(strings.Join(has, ", "))
		ask := interact.Flag(cmd, "provider", "provider ("+list+")")
		if err := session.Fill([]interact.Value{ask}, nil); err != nil {
			return fmt.Errorf("%w: the project has %s", err, list)
		}
		zone.Provider, _ = cmd.Flags().GetString("provider")
	}
	change, err := settings.AddZone(name, zone)
	if err != nil {
		return fmt.Errorf("%w\nnothing changed", err)
	}
	provider := change.Zone.Provider
	if change.Added && change.Zone.Parent != "" {
		if err := checkMakesZones(cmd, settings, name, provider); err != nil {
			return fmt.Errorf("%w\nnothing changed", err)
		}
	}
	report.Elsewhere(cmd.ErrOrStderr(), p)
	out := cmd.OutOrStdout()
	if change.OnlyProvider {
		fmt.Fprintf(out, "info: using provider %s (only provider)\n", provider)
	}
	if !change.Added {
		fmt.Fprintf(out, "%s states that already\n", project.File)
		return nil
	}
	if change.ParentAdded {
		report.ParentAdded(out, change.Zone.Parent, provider)
	}
	report.ZoneAdded(out, name, change.Zone)
	if change.Zone.Parent == "" {
		fmt.Fprintf(out, "info: make sure %s exists at %s before a cluster that names it is synced\n", name, provider)
	} else {
		fmt.Fprintf(out, "info: cluster sync makes %s once a cluster names it in dns.app_zones\n", name)
	}
	yes, err := session.Confirm("write this to "+project.File+"?", "nothing changed")
	if err != nil || !yes {
		return err
	}
	if err := settings.Save(); err != nil {
		return err
	}
	fmt.Fprintf(out, "changed %s\n", project.File)
	return nil
}

// checkMakesZones refuses a parent for the zone when its provider's driver can't make zones.
func checkMakesZones(cmd *cobra.Command, settings *model.Settings, zone, provider string) error {
	env, err := flags.ProjectEnv(cmd)
	if err != nil {
		return err
	}
	stated, err := settings.DNS()
	if err != nil {
		return err
	}
	err = dns.CheckMakesZones(cmd.Context(), env, provider, stated.Providers[provider])
	if errors.Is(err, dns.ErrNoZones) {
		return report.NoZones(zone, provider)
	}
	return err
}

func zoneRemoveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove <zone>",
		Short: "Take a zone out of the project",
		Long: "Takes `<zone>` out of `dns.zones` in `" + project.File + "`. It refuses a zone that a cluster names in `dns.app_zones`, that another zone has as its `parent` or that `dns.infra.parent` names, and says who uses it and which command frees it. A zone the project does not state is said and left.\n\n" +
			"It deletes nothing at the provider: the zone, its delegation, records and grants stay there.\n\n" +
			"In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`.",
		Example:           "  autark8s dns zone remove apps.example.com",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completion.Names(completion.DNSZone),
		RunE: func(cmd *cobra.Command, args []string) error {
			return removeZone(cmd, args[0])
		},
	}
	interact.AddApply(cmd)
	return cmd
}

// removeZone takes the zone out once the person agrees.
func removeZone(cmd *cobra.Command, name string) error {
	root, err := flags.ProjectRoot(cmd)
	if err != nil {
		return err
	}
	p := model.Open(root)
	settings, err := p.Settings()
	if err != nil {
		return err
	}
	zone, removed, err := settings.RemoveZone(name)
	if err != nil {
		return fmt.Errorf("%w\nnothing changed", err)
	}
	report.Elsewhere(cmd.ErrOrStderr(), p)
	out := cmd.OutOrStdout()
	if !removed {
		fmt.Fprintf(out, "%s does not state %s\nnothing changed\n", project.File, topology.Printable(name))
		return nil
	}
	fmt.Fprintf(out, "would remove dns.zones.%s from %s\n", name, project.File)
	fmt.Fprintf(out, "warning: stays at %s: the zone %s, its delegation, records and grants. autark8s deletes nothing at a provider\n", zone.Provider, name)
	yes, err := interact.New(cmd).Confirm("write this to "+project.File+"?", "nothing changed")
	if err != nil || !yes {
		return err
	}
	if err := settings.Save(); err != nil {
		return err
	}
	fmt.Fprintf(out, "changed %s\n", project.File)
	return nil
}
