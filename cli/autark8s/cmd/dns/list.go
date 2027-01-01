// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

const addFirstProvider = "add one with `autark8s dns provider add <name> --driver <driver>`"

func providerListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "Show the project's DNS providers",
		Long: "Shows each entry of `dns.providers` in `" + project.File + "`: its driver, what the driver can do, whether it serves the project's domain, its credentials file and how many zones the project has at it.\n\n" +
			"The driver is asked what it can do only if it is installed; otherwise, and when it does not answer, that column is `-` and a warning says why. " +
			"It installs nothing, decrypts nothing, reaches no provider and changes nothing.",
		Example:           "  autark8s dns provider list",
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, _ []string) error {
			use, err := readUse(cmd)
			if err != nil {
				return err
			}
			return listProviders(cmd, use)
		},
	}
}

func zoneListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "Show the project's zones and what uses them",
		Long: "Shows the project's domain and each zone of `dns.zones` in `" + project.File + "`: the provider that serves it, its parent and what uses it, " +
			"which is the clusters that name it in `dns.app_zones`, the domain and the zones it is the parent of. It reads the project's files and no provider, and changes nothing.",
		Example:           "  autark8s dns zone list",
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, _ []string) error {
			use, err := readUse(cmd)
			if err != nil {
				return err
			}
			return listZones(cmd, use)
		},
	}
}

// readUse is the project's DNS and what every cluster has of it.
func readUse(cmd *cobra.Command) (model.DNSUse, error) {
	root, err := flags.ProjectRoot(cmd)
	if err != nil {
		return model.DNSUse{}, err
	}
	p := model.Open(root)
	use, err := p.DNSUse()
	if err == nil {
		report.Elsewhere(cmd.ErrOrStderr(), p)
	}
	return use, err
}

func listProviders(cmd *cobra.Command, use model.DNSUse) error {
	out := cmd.OutOrStdout()
	if len(use.DNS.Providers) == 0 {
		fmt.Fprintln(out, "the project has no DNS provider: "+addFirstProvider)
		return report.Broken(out, use.Broken)
	}
	capabilities, err := capabilities(cmd, use.DNS.Providers)
	if err != nil {
		return err
	}
	zones := map[string]int{}
	for _, zone := range use.Zones {
		zones[zone.Provider]++
	}
	var rows [][]string
	for _, name := range sorted(use.DNS.Providers) {
		p := use.DNS.Providers[name]
		infra := "no"
		if name == use.DNS.Infra.Provider {
			infra = "yes"
		}
		rows = append(rows, []string{name, p.Driver, capabilities[name], infra, p.Credentials, strconv.Itoa(zones[name])})
	}
	report.Table(out, []string{"NAME", "DRIVER", "CAPS", "INFRA", "CREDENTIALS", "ZONES"}, rows)
	return report.Broken(out, use.Broken)
}

// capabilities asks each installed driver what it can do. A driver that can't be asked has no entry, and a warning says why.
func capabilities(cmd *cobra.Command, providers map[string]project.DNSProvider) (map[string]string, error) {
	warnings := cmd.ErrOrStderr()
	env, err := flags.ProjectEnv(cmd)
	if err != nil {
		fmt.Fprintf(warnings, "warning: no driver was asked what it can do: %v\n", err)
		return nil, cmd.Context().Err()
	}
	restore, err := withoutAutoInstall()
	if err != nil {
		return nil, err
	}
	defer restore()
	said := map[string]string{}
	for _, name := range sorted(providers) {
		driver, err := dns.Open(cmd.Context(), env, name, providers[name])
		if stopped := cmd.Context().Err(); stopped != nil {
			return nil, stopped
		}
		if err != nil {
			fmt.Fprintf(warnings, "warning: the driver of %s was not asked what it can do: %v\n", topology.Printable(name), err)
			continue
		}
		said[name] = cmp.Or(strings.Join(driver.Capabilities(), ", "), "none")
	}
	return said, nil
}

// withoutAutoInstall keeps a mise shim from installing the driver it stands for. A driver inherits this process's environment.
func withoutAutoInstall() (restore func(), err error) {
	const variable = "MISE_AUTO_INSTALL"
	was, set := os.LookupEnv(variable)
	restore = func() {
		if set {
			_ = os.Setenv(variable, was)
		} else {
			_ = os.Unsetenv(variable)
		}
	}
	return restore, os.Setenv(variable, "false")
}

func listZones(cmd *cobra.Command, use model.DNSUse) error {
	out := cmd.OutOrStdout()
	switch {
	case len(use.Zones) > 0:
		var rows [][]string
		for _, zone := range use.Zones {
			rows = append(rows, []string{zone.Name, zone.Provider, zone.Parent, usedBy(zone)})
		}
		report.Table(out, []string{"ZONE", "PROVIDER", "PARENT", "USED BY"}, rows)
	case len(use.DNS.Providers) == 0:
		fmt.Fprintln(out, "the project has no DNS zone, and no provider to serve one: "+addFirstProvider)
	default:
		fmt.Fprintln(out, "the project has no DNS zone: add one with `autark8s dns zone add <zone> --provider <name>`")
	}
	return report.Broken(out, use.Broken)
}

// usedBy says what uses the zone, for a person.
func usedBy(zone model.ZoneUse) string {
	var by []string
	if len(zone.Clusters) > 0 {
		by = append(by, strings.Join(zone.Clusters, ", "))
	}
	if zone.Domain {
		by = append(by, "(infra domain)")
	}
	children := zone.Children
	if zone.DomainParent {
		children = append([]string{"the infra domain"}, children...)
	}
	if len(children) > 0 {
		by = append(by, "(parent of "+strings.Join(children, ", ")+")")
	}
	return strings.Join(by, " ")
}

func sorted(providers map[string]project.DNSProvider) []string {
	return slices.Sorted(maps.Keys(providers))
}
