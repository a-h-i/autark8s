// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/declare"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

func dnsRemoveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove <cluster> <zone>",
		Short: "Stop a cluster writing a zone",
		Long: "Takes `<zone>` out of `dns.app_zones` in the cluster's topology file, and writes no other file. When the cluster then writes no zone at the zone's provider, its `dns.writers` entry there goes too; the writer's credentials stay, and `autark8s cluster dns writer remove` takes them out. The zone stays in `" + project.File + "`, and `autark8s dns zone remove` takes it out. Comments and layout of the topology file may change.\n\n" +
			"It deletes nothing at the provider: it names the zone, the records and the grant that stay there. A zone the cluster does not name is said and left.\n\n" +
			"In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. Then run `autark8s cluster sync <cluster>`, which says what stops and writes the files that follow, and commit and push. Until then the cluster stays as it was.",
		Example:           "  autark8s cluster dns remove ci apps.example.com",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completion.AppZones,
		RunE: func(cmd *cobra.Command, args []string) error {
			return removeZone(cmd, args[0], args[1])
		},
	}
	interact.AddApply(cmd)
	return cmd
}

// removeZone takes the zone from the cluster once the person agrees.
func removeZone(cmd *cobra.Command, cluster, zone string) error {
	d, err := openDNS(cmd, cluster)
	if err != nil {
		return err
	}
	removal, err := d.cluster.RemoveAppZone(zone)
	if err != nil {
		return err
	}
	part, err := declare.NoZone(d.cluster, d.root, zone, removal, d.saved)
	if err != nil {
		return err
	}
	return d.run(declare.Next(cluster), nil, part)
}

func writerRemoveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove <cluster> <provider>",
		Short: "Take a cluster's DNS writer at a provider out",
		Long: "Removes `kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml` and the cluster's `dns.writers` entry for the provider, and changes nothing that follows from them. Comments and layout of the topology file may change.\n\n" +
			"A cluster that still writes zones at the provider keeps them in `dns.app_zones`, and its external-dns and its certificates for them stop once the sync has run and its files are pushed. `autark8s cluster dns writer add` gives it a writer again, also one with another identity or none.\n\n" +
			"It deletes nothing at the provider: revoke the credentials and grants there. It does not ask the provider anything.\n\n" +
			"In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. Then run `autark8s cluster sync <cluster>`, which says what stops and writes the files that follow, and commit and push. Run the sync before the push: `kustomization.yaml` in that folder lists the file until then, so Flux can't build the cluster's controllers, and keeps what runs as it is.",
		Example:           "  autark8s cluster dns writer remove ci main",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completion.Names(completion.Cluster, completion.DNSProvider),
		RunE: func(cmd *cobra.Command, args []string) error {
			return removeWriter(cmd, args[0], args[1])
		},
	}
	interact.AddApply(cmd)
	return cmd
}

// removeWriter takes the writer out once the person agrees.
func removeWriter(cmd *cobra.Command, cluster, provider string) error {
	d, err := openDNS(cmd, cluster)
	if err != nil {
		return err
	}
	was, err := d.cluster.RemoveWriter(provider)
	if err != nil {
		return err
	}
	part, err := declare.NoWriter(d.cluster, d.root, provider, was, d.saved)
	if err != nil {
		return err
	}
	return d.run(declare.Next(cluster), nil, part)
}
