// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func dnsRemoveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove <cluster> <zone>",
		Short: "Stop a cluster writing a zone",
		Long: "Takes `<zone>` out of `dns.app_zones` of the cluster, and writes the cluster's files that follow, as `autark8s cluster sync <cluster> --files-only` does. When the cluster then writes no zone at the zone's provider, its `dns.writers` entry there goes too, and its external-dns; the writer's credentials stay, and `autark8s cluster dns writer remove` takes them out. The zone stays in `" + project.File + "`, and `autark8s dns zone remove` takes it out. Comments and layout of the topology file may change.\n\n" +
			"It deletes nothing at the provider: it names the zone, the records and the grant that stay there. A zone the cluster does not name is said and left.\n\n" +
			"In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. Commit and push the files, and Flux applies them.",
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
	e, err := openEdit(cmd, cluster)
	if err != nil {
		return err
	}
	removal, err := e.cluster.RemoveAppZone(zone)
	if err != nil {
		return err
	}
	_, plan, err := e.plan()
	if err != nil {
		return err
	}
	warn(cmd, e.project)
	nameRetention(cmd, plan)
	out := cmd.OutOrStdout()
	if !removal.Removed {
		fmt.Fprintf(out, "%s does not name %s in dns.app_zones\n", cluster, printable.Name(zone))
	} else {
		file := topology.ClusterFile("", cluster)
		fmt.Fprintf(out, "would remove %s from dns.app_zones in %s\n", zone, file)
		if removal.LastAtProvider && removal.Identity != "" {
			provider := removal.Zone.Provider
			fmt.Fprintf(out, "would remove dns.writers.%s from %s: %s writes no other zone at %s\n", provider, file, cluster, provider)
		}
	}
	e.show(plan)
	if removal.Removed && removal.Zone.Provider != "" {
		if err := e.nameLeft(zone, removal, plan.HasACMEIssuers); err != nil {
			return err
		}
	}
	_, err = e.save(plan)
	return err
}

// nameLeft says what the removal of a zone leaves in the project and at the provider, and what takes the former out.
func (e *edit) nameLeft(zone string, removal model.AppZoneRemoval, certificates bool) error {
	out, cluster, provider := e.cmd.OutOrStdout(), e.cluster.Name(), removal.Zone.Provider
	if certificates {
		fmt.Fprintf(out, "warning: no certificate for a name in %s can be issued or renewed any more: take such names out of the apps first\n", zone)
	}
	fmt.Fprintf(out, "info: stays in the project: %s in %s: `autark8s dns zone remove %s` takes it out\n", zone, project.File, zone)
	if removal.LastAtProvider {
		file := project.DNSWriterPath(cluster, provider)
		if _, err := os.Stat(filepath.Join(e.root, file)); err == nil {
			fmt.Fprintf(out, "info: stays in the project: %s, listed in %s: `autark8s cluster dns writer remove %s %s` takes both out\n",
				file, path.Join(path.Dir(file), "kustomization.yaml"), cluster, provider)
		}
		e.nameTSIGKey(provider)
	}
	left := []string{"the zone " + zone}
	if removal.Zone.Parent != "" {
		left = append(left, "its delegation from "+removal.Zone.Parent)
	}
	left = append(left, "the records marked "+entail.Owner(cluster, provider))
	if removal.Identity != "" {
		left = append(left, "the grant to "+printable.Text(removal.Identity))
	}
	fmt.Fprintf(out, "warning: stays at %s: %s. autark8s deletes nothing at a provider\n", provider, strings.Join(left, ", "))
	return nil
}

// nameTSIGKey says that the ADI bridge's TSIG files keep the provider's key, when the cluster has them.
func (e *edit) nameTSIGKey(provider string) {
	var files []string
	for _, folder := range []string{"controllers", "configs"} {
		file := path.Join("kubernetes", e.cluster.Name(), folder, entail.TSIGFile)
		if _, err := os.Stat(filepath.Join(e.root, file)); err == nil {
			files = append(files, file)
		}
	}
	if len(files) > 0 {
		fmt.Fprintf(e.cmd.OutOrStdout(), "info: stays in the project: a key for %s in %s, if they hold one\n", provider, strings.Join(files, " and "))
	}
}

func writerRemoveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove <cluster> <provider>",
		Short: "Take a cluster's DNS writer at a provider out",
		Long: "Removes `kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml`, its line in that folder's `kustomization.yaml` and the cluster's `dns.writers` entry for the provider, and writes the cluster's files that follow, as `autark8s cluster sync <cluster> --files-only` does. Comments and layout of the changed files may change.\n\n" +
			"A cluster that still writes zones at the provider keeps them in `dns.app_zones`, and its external-dns and its certificates for them stop: the command names them before it asks. `autark8s cluster dns writer add` gives it a writer again, also one with another identity or none.\n\n" +
			"It deletes nothing at the provider: revoke the credentials and grants there. It does not ask the provider anything.\n\n" +
			"In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. Commit and push the files, and Flux applies them.",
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
	e, err := openEdit(cmd, cluster)
	if err != nil {
		return err
	}
	removal, err := e.cluster.RemoveWriter(provider)
	if err != nil {
		return err
	}
	_, plan, err := e.plan()
	if err != nil {
		return err
	}
	warn(cmd, e.project)
	nameRetention(cmd, plan)
	// The writer that is being taken out is not one to add.
	plan.Unwritten = slices.DeleteFunc(plan.Unwritten, func(p string) bool { return p == provider })
	out := cmd.OutOrStdout()
	if removal.Nothing() {
		fmt.Fprintf(out, "%s has no writer for %s\n", cluster, printable.Name(provider))
	}
	if removal.Was.HasFile {
		fmt.Fprintf(out, "would remove %s\n", removal.Was.File)
	}
	if removal.List != "" {
		fmt.Fprintf(out, "would remove %s from %s\n", path.Base(removal.Was.File), removal.List)
	}
	if removal.Was.Identity != "" {
		fmt.Fprintf(out, "would remove dns.writers.%s from %s\n", provider, topology.ClusterFile("", cluster))
	}
	e.show(plan)
	if err := e.nameStops(provider, removal, plan.HasACMEIssuers); err != nil {
		return err
	}
	_, err = e.save(plan)
	return err
}

// nameStops says what stops without the writer, and what stays.
func (e *edit) nameStops(provider string, removal model.WriterRemoval, certificates bool) error {
	out, cluster := e.cmd.OutOrStdout(), e.cluster.Name()
	if removal.Was.HasFile {
		zones, err := e.cluster.ZonesAt(provider)
		if err != nil {
			return err
		}
		if len(zones) > 0 {
			stops := "external-dns"
			if certificates {
				stops = "external-dns and certificates"
			}
			fmt.Fprintf(out, "warning: %s of %s stop for %s at %s: their records stay as they are and are no longer updated\n",
				stops, cluster, strings.Join(zones, ", "), provider)
			fmt.Fprintf(out, "info: `autark8s cluster dns writer add %s %s` gives it a writer again\n", cluster, provider)
		}
		e.nameTSIGKey(provider)
	}
	if removal.Was.HasFile || removal.Was.Identity != "" {
		grant := "any grant to its writer"
		if removal.Was.Identity != "" {
			grant = "the grants to " + printable.Text(removal.Was.Identity)
		}
		fmt.Fprintf(out, "warning: stays at %s: the credentials and %s. autark8s deletes nothing at a provider: revoke them there\n", provider, grant)
	}
	return nil
}
