// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/model"
)

func dnsListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list [cluster]",
		Short: "Show the zones each cluster writes",
		Long: "Shows each zone that every cluster, or one cluster, writes: its own name under the project's domain (`infra`) and the zones of its `dns.app_zones` (`app`), " +
			"with the provider, the writer's file and the identity that `dns.writers` states. It reads the project's files, decrypts nothing, reaches no provider and changes nothing.",
		Example:           "  autark8s cluster dns list\n  autark8s cluster dns list ci",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completion.Names(completion.Cluster),
		RunE: func(cmd *cobra.Command, args []string) error {
			return listDNS(cmd, args, []string{"CLUSTER", "ZONE", "ROLE", "PROVIDER", "WRITER FILE", "WRITER PRINCIPAL"}, zoneRows)
		},
	}
}

func writerListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list [cluster]",
		Short: "Show the DNS writers of each cluster",
		Long: "Shows, for every cluster or one cluster, each provider it writes a zone at: whether the writer's file is there, the identity that `dns.writers` states and the zones the cluster writes with it. " +
			"With a driver that can't make zones, the writer holds rights on the whole domain. " +
			"For a missing file it names the command that makes it. A writer that is left at a provider where the cluster writes no zone is listed too. " +
			"It reads the project's files, decrypts nothing, reaches no provider and changes nothing.",
		Example:           "  autark8s cluster dns writer list\n  autark8s cluster dns writer list ci",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completion.Names(completion.Cluster),
		RunE: func(cmd *cobra.Command, args []string) error {
			return listDNS(cmd, args, []string{"CLUSTER", "PROVIDER", "WRITER FILE", "PRINCIPAL", "WRITES"}, writerRows)
		},
	}
}

// listDNS prints the rows of each cluster as one table, and then a line for each cluster that has none.
func listDNS(cmd *cobra.Command, args, header []string, rowsOf func(model.ClusterUse) [][]string) error {
	root, err := flags.ProjectRoot(cmd)
	if err != nil {
		return err
	}
	p := model.Open(root)
	use, err := p.DNSUse(args...)
	if err != nil {
		return err
	}
	var rows [][]string
	var empty []string
	for _, c := range use.Clusters {
		own := rowsOf(c)
		rows = append(rows, own...)
		if len(own) == 0 {
			empty = append(empty, noDNS(use, c.Cluster))
		}
	}

	warn(cmd, p)
	out := cmd.OutOrStdout()
	if len(use.Clusters) == 0 && len(use.Broken) == 0 {
		fmt.Fprintln(out, "the project has no cluster: add one with `autark8s cluster add <name>`")
	}
	if len(rows) > 0 {
		report.Table(out, header, rows)
	}
	for _, line := range empty {
		fmt.Fprintln(out, line)
	}
	return report.Broken(out, use.Broken)
}

// noDNS says the cluster writes no zone, and names the command that adds its first.
func noDNS(use model.DNSUse, cluster string) string {
	next := fmt.Sprintf("`autark8s cluster dns add %s <zone>`", cluster)
	if len(use.DNS.Providers) == 0 {
		next = "`autark8s dns provider add <name> --driver <driver>`, then " + next
	}
	return cluster + " writes no DNS zone: add one with " + next
}

func zoneRows(c model.ClusterUse) [][]string {
	writers := map[string]model.ProviderWriter{}
	for _, w := range c.Writers {
		writers[w.Provider] = w
	}
	var rows [][]string
	for _, zone := range c.Zones {
		role := "app"
		if zone.Infra {
			role = "infra"
		}
		w := writers[zone.Provider]
		file := w.File
		if file != "" && !w.HasFile {
			file += " (missing)"
		}
		rows = append(rows, []string{c.Cluster, zone.Name, role, zone.Provider, file, w.Identity})
	}
	return rows
}

func writerRows(c model.ClusterUse) [][]string {
	var rows [][]string
	for _, w := range c.Writers {
		file := "present"
		switch {
		case w.HasFile:
		case len(w.Zones) > 0:
			file = fmt.Sprintf("missing (run `autark8s cluster dns writer add %s %s`)", c.Cluster, w.Provider)
		default:
			file = "missing"
		}
		rows = append(rows, []string{c.Cluster, w.Provider, file, w.Identity, strings.Join(w.Zones, ", ")})
	}
	return rows
}
