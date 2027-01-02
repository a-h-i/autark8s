// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/declare"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

const issuerNames = "An issuer is `selfsigned`, or one that `certificates.issuers` in `autark8s.yaml` declares."

func issuerCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "issuer",
		Short: "Change which certificate issuers a cluster runs",
	}
	cmd.AddCommand(issuerAddCommand(), issuerRemoveCommand(), issuerDefaultCommand(), issuerListCommand())
	return cmd
}

func issuerAddCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add <cluster> <issuer>...",
		Short: "Run more certificate issuers in a cluster",
		Long: "Adds the issuers to `certificates.issuers` in the cluster's topology file, after those it lists, and writes no other file. The other settings of the topology file stay as they are; its comments and layout may change. " + issuerNames + " Another name is refused.\n\n" +
			"An issuer the file lists already is named and left. An issuer that `autark8s.yaml` declares waits until the cluster has the credentials of a DNS writer, which `autark8s cluster issuer list` shows. " +
			"The only issuer of a cluster is the default of its apps. When another one joins it, the command also states it as `certificates.default_issuer`, so it stays the default.\n\n" +
			syncNext,
		Example:           "  autark8s cluster issuer add ci selfsigned\n  autark8s cluster issuer add ci letsencrypt-dns01 --apply",
		Args:              cobra.MinimumNArgs(2),
		ValidArgsFunction: completion.AddIssuers,
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeTopology(cmd, args[0], declare.Issuers, func(c *model.Cluster) (model.IssuerChange, error) { return c.AddIssuers(args[1:]...) })
		},
	}
	interact.AddApply(cmd)
	return cmd
}

func issuerRemoveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove <cluster> <issuer>...",
		Short: "Stop running certificate issuers in a cluster",
		Long: "Takes the issuers out of `certificates.issuers` in the cluster's topology file, and writes no other file. The other settings of the topology file stay as they are; its comments and layout may change. " + issuerNames + "\n\n" +
			"An issuer the file does not list is named and left, and one that it lists can go also when `autark8s.yaml` no longer declares it. Without its last issuer the list stays as `[]`. " +
			"When `certificates.default_issuer` names what goes, the setting goes with it, and an issuer that is left alone is the default. While several are left the command refuses: choose another default first, with `autark8s cluster issuer default`. After the sync, `autark8s check` names each certificate that asks for an issuer the cluster does not run.\n\n" +
			syncNext,
		Example:           "  autark8s cluster issuer remove ci letsencrypt-dns01",
		Args:              cobra.MinimumNArgs(2),
		ValidArgsFunction: completion.RemoveIssuers,
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeTopology(cmd, args[0], declare.Issuers, func(c *model.Cluster) (model.IssuerChange, error) { return c.RemoveIssuers(args[1:]...) })
		},
	}
	interact.AddApply(cmd)
	return cmd
}

func issuerDefaultCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "default <cluster> <issuer>",
		Short: "Choose the certificate issuer of a cluster's apps",
		Long: "States the issuer as `certificates.default_issuer` in the cluster's topology file, and writes no other file. The other settings of the topology file stay as they are; its comments and layout may change. Apps whose certificate names `${CLUSTER_ISSUER}` get it, such as Forgejo, LGTM and Radar.\n\n" +
			"The cluster need not list the issuer, since it can be a `ClusterIssuer` of your own. The command then says so, and `autark8s check` looks for it. " +
			"It warns when `selfsigned` becomes the default of the cluster that receives the telemetry.\n\n" +
			syncNext,
		Example:           "  autark8s cluster issuer default ci selfsigned",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completion.DefaultIssuer,
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeTopology(cmd, args[0], declare.DefaultIssuer, func(c *model.Cluster) (model.IssuerChange, error) { return c.SetDefaultIssuer(args[1]) })
		},
	}
	interact.AddApply(cmd)
	return cmd
}

func issuerListCommand() *cobra.Command {
	return &cobra.Command{
		Use:               "list [cluster]",
		Short:             "Show which certificate issuers each cluster states that it runs",
		Long:              "Shows what is stated: the issuers each cluster lists in `certificates.issuers` of its topology file, or those of one cluster, the default of its apps, and why an issuer waits, such as for the credentials of a DNS writer. After a change that no sync has carried out yet, `autark8s check` names the files that don't follow. It reads the project's files and no cluster, and changes nothing.",
		Example:           "  autark8s cluster issuer list\n  autark8s cluster issuer list ci",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completion.Names(completion.Cluster),
		RunE:              listIssuers,
	}
}

func listIssuers(cmd *cobra.Command, args []string) error {
	root, err := flags.ProjectRoot(cmd)
	if err != nil {
		return err
	}
	p := model.Open(root)
	settings, err := p.Settings()
	if err != nil {
		return err
	}
	declared, err := settings.Certificates()
	if err != nil {
		return err
	}
	use, err := p.DNSUse(args...)
	if err != nil {
		return err
	}
	var lines []string
	for _, c := range use.Clusters {
		line, err := statedIssuers(p, declared, use, c)
		if err != nil {
			return err
		}
		lines = append(lines, c.Cluster+": "+line)
	}
	warn(cmd, p)
	for _, line := range lines {
		fmt.Fprintln(cmd.OutOrStdout(), line)
	}
	return report.Broken(cmd.OutOrStdout(), use.Broken)
}

// statedIssuers is the issuers that the cluster lists, and why it does not run each of them.
func statedIssuers(p *model.Project, declared project.Certificates, use model.DNSUse, c model.ClusterUse) (string, error) {
	cluster, err := p.Cluster(c.Cluster)
	if err != nil {
		return "", err
	}
	stated, err := cluster.Read("certificates")
	if err != nil {
		return "", err
	}
	issuers, err := stated.CertificateIssuers()
	if err != nil {
		return "", err
	}
	var acme, unknown []string
	for _, name := range issuers {
		switch {
		case name == project.ReservedIssuer:
		case declared.CheckIssuer(name) != nil:
			unknown = append(unknown, name)
		default:
			acme = append(acme, name)
		}
	}
	line, err := withDefault(issuers, stated)
	if err != nil {
		return "", err
	}
	if lacks := lacksWriter(use, c); len(acme) > 0 && lacks != "" {
		waits := " waits, since "
		if len(acme) > 1 {
			waits = " wait, since "
		}
		line += ": " + declare.Listed(acme) + waits + lacks
	}
	if len(unknown) > 0 {
		line += ": " + project.File + " does not declare " + declare.Listed(unknown)
	}
	return line, nil
}

// withDefault is the issuers for a person, with the default of the cluster's apps.
func withDefault(issuers []string, stated topology.Cluster) (string, error) {
	issuer, err := stated.ClusterIssuer()
	if err != nil {
		return "", err
	}
	shown := slices.Clone(issuers)
	at := slices.Index(shown, issuer)
	if at >= 0 {
		shown[at] += " (default)"
	}
	line := declare.Listed(shown)
	switch {
	case at >= 0:
	case issuer != "":
		line += ", and the default is " + issuer + ", which it does not list"
	case len(issuers) > 1:
		line += ", without a default"
	}
	return line, nil
}

// lacksWriter says what the cluster needs before its ACME issuers can prove a name, or "" once one of its DNS writers has credentials.
func lacksWriter(use model.DNSUse, c model.ClusterUse) string {
	if len(c.Zones) == 0 {
		return noDNS(use, c.Cluster)
	}
	var add []string
	for _, w := range c.Writers {
		switch {
		case len(w.Zones) == 0:
		case w.HasFile:
			return ""
		default:
			add = append(add, fmt.Sprintf("`autark8s cluster dns writer add %s %s`", c.Cluster, w.Provider))
		}
	}
	return c.Cluster + " has no credentials of a DNS writer: run " + strings.Join(add, " or ")
}
