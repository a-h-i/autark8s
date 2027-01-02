// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/credentials"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/declare"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// zoneFlags are what cluster dns add is given beside its arguments.
type zoneFlags struct {
	provider, parent string
	writer           writerFlags
}

func dnsAddCommand() *cobra.Command {
	var given zoneFlags
	cmd := &cobra.Command{
		Use:   "add <cluster> <zone>",
		Short: "Give a cluster's apps names in a zone",
		Long: "Adds `<zone>` to `dns.app_zones` in the cluster's topology file, and writes no file that follows from it. A zone that `dns.zones` in `" + project.File + "` lacks is added there too, as `autark8s dns zone add` does, with its `--parent` when you give one; comments and layout of the changed files may change.\n\n" +
			"When the cluster has no writer at the zone's provider, the command makes it, as `autark8s cluster dns writer add` does: `--writer`, `--credentials` and `--same-credentials` are that command's. A writer file that is there is not asked about, and is replaced only when `--credentials` or `--same-credentials` is given.\n\n" +
			"`--provider` is needed for a new zone when the project has several. A zone that the project states needs neither `--provider` nor `--parent`.\n\n" +
			"It refuses a provider the project does not have, which `autark8s dns provider add` adds, a zone that is stated with another provider or parent, `--parent` when the provider's driver can't make zones, and `--writer` when it can't grant one its zones. `cluster sync` judges the rest of the cluster's DNS.\n\n" +
			"It shows everything it would write before it asks. In a terminal it asks for what is missing, but with `--apply` not for a parent: a new zone then gets the one `--parent` names, or none. Elsewhere it writes nothing without `--apply`. It changes nothing at the provider. Then run `autark8s cluster sync <cluster>`, which makes a zone that has a parent, grants the writer its zones and writes the files that follow, and commit and push.",
		Example: "  autark8s cluster dns add ci apps.example.com\n" +
			"  autark8s cluster dns add ci apps.example.com --parent example.com --credentials writer.yaml\n" +
			"  secret-tool lookup dns ci | autark8s cluster dns add ci apps.example.com --provider main --credentials - --apply\n" +
			"  autark8s cluster dns add ci staging.example.com --apply",
		Args: cobra.ExactArgs(2),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, typed string) ([]cobra.Completion, cobra.ShellCompDirective) {
			if len(args) == 0 {
				return completion.Names(completion.Cluster)(cmd, args, typed)
			}
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := refuseEmpty(cmd, "provider", "parent", "writer", "credentials"); err != nil {
				return err
			}
			return addZone(cmd, args[0], args[1], given)
		},
	}
	cmd.Flags().StringVar(&given.provider, "provider", "", "the entry of dns.providers that serves a new zone; needed when the project has several")
	cmd.Flags().StringVar(&given.parent, "parent", "", "the zone above a new zone that sync delegates it from, such as example.com")
	addWriterFlags(cmd, &given.writer)
	_ = cmd.RegisterFlagCompletionFunc("provider", completion.Value(completion.DNSProvider))
	_ = cmd.RegisterFlagCompletionFunc("parent", cobra.NoFileCompletions)
	interact.AddApply(cmd)
	return cmd
}

// addZone gives the cluster the zone, and what it lacks for it, once the person agrees.
func addZone(cmd *cobra.Command, cluster, zone string, given zoneFlags) error {
	d, err := openDNS(cmd, cluster)
	if err != nil {
		return err
	}
	if err := credentials.Check(d.session, given.writer.credentials); err != nil {
		return err
	}
	settings, err := d.project.Settings()
	if err != nil {
		return err
	}
	provider, known, err := d.zoneProvider(settings, zone, given.provider)
	if err != nil {
		return err
	}
	env, err := tool.For(d.root)
	if err != nil {
		return err
	}
	stated, err := d.provider(provider)
	if err != nil {
		return err
	}
	driver, err := dns.Open(cmd.Context(), env, provider, stated)
	if err != nil {
		return err
	}
	if err := checkGrants(driver, given.writer.identity); err != nil {
		return err
	}
	if given.parent != "" && !driver.Has(sdk.Zones) {
		return report.NoZones(zone, provider)
	}
	if !known {
		if d.session.Terminal() && !d.session.ApplyGiven() {
			yes, err := d.session.Accept(zone + " is not in " + project.File + "; add it?")
			if err != nil || !yes {
				fmt.Fprintln(cmd.ErrOrStderr(), "nothing changed")
				return err
			}
		}
		if given.parent == "" && driver.Has(sdk.Zones) && !d.session.ApplyGiven() {
			ask := interact.Arg("parent", "parent zone to create and delegate it from; none if "+zone+" exists already", &given.parent)
			if err := d.session.Offer(ask); err != nil {
				return err
			}
		}
	}

	change, err := settings.AddZone(zone, project.DNSZone{Provider: provider, Parent: given.parent})
	if err != nil {
		return err
	}
	added, err := d.cluster.AddAppZone(zone)
	if err != nil {
		return err
	}
	writer, readable, err := d.zoneWriter(env, provider, stated, driver, given.writer)
	if err != nil {
		return err
	}
	sharing, err := d.cluster.ClustersNaming(zone)
	if err != nil {
		return err
	}
	d.newWriter = writer.Change
	next := declare.Next(cluster)
	if !change.Added && !added && writer.Change != nil {
		next = declare.WriterNext(cluster, *writer.Change)
	}
	return d.run(next, readable, declare.Zone(d.cluster, d.root, settings, change, added, sharing, writer, d.saved))
}

// zoneProvider is the provider of the zone, asked for when a new zone could be at several. known says the project states the zone.
func (d *dnsChange) zoneProvider(settings *model.Settings, zone, given string) (provider string, known bool, err error) {
	stated, err := settings.DNS()
	if err != nil {
		return "", false, err
	}
	if is, ok := stated.Zones[zone]; ok {
		if given == "" {
			given = is.Provider
		}
		provider, _, err = settings.ZoneProvider(zone, given)
		return provider, true, err
	}
	if err := project.CheckZoneName(zone); err != nil {
		return "", false, err
	}
	if has := settings.DNSProviders(); given == "" && len(has) > 1 {
		list := printable.Text(strings.Join(has, ", "))
		ask := interact.Arg("provider", "provider ("+list+")", &given)
		ask.Check = func(answer string) error {
			if !slices.Contains(has, answer) {
				return fmt.Errorf("the project has %s", list)
			}
			return nil
		}
		if given == "" && !d.session.Terminal() {
			return "", false, fmt.Errorf("missing --provider: the project has %s", list)
		}
		if err := d.session.Fill([]interact.Value{ask}, nil); err != nil {
			return "", false, err
		}
	}
	provider, _, err = settings.ZoneProvider(zone, given)
	return provider, false, err
}

// zoneWriter gives the cluster what its writer at the provider lacks, or what the flags replace, and the readable files that new
// credentials came from.
func (d *dnsChange) zoneWriter(env tool.Env, provider string, stated project.DNSProvider, driver *dns.Driver, given writerFlags) (made declare.ZoneWriter, readable []string, err error) {
	made.Grants = driver.Has(sdk.WriterGrants)
	was, err := d.cluster.Writer(provider)
	if err != nil {
		return made, nil, err
	}
	replaces := given.credentials != "" || given.same
	if was.HasFile && !replaces {
		made.Kept = &was
		if given.identity == "" {
			return made, nil, nil
		}
	}
	writer := model.Writer{Identity: given.identity}
	if !was.HasFile || replaces {
		accepted, err := d.accepts(driver, given)
		if err != nil {
			return made, nil, err
		}
		if !was.HasFile {
			fmt.Fprintf(d.cmd.OutOrStdout(), "%s has no writer for %s; set up %s\n", d.cluster.Name(), provider, was.File)
			if writer.Identity == "" {
				if writer.Identity, err = d.askIdentity(provider, was, driver); err != nil {
					return made, nil, err
				}
			}
		}
		if writer.Credentials, readable, err = d.writerCredentials(env, provider, stated, accepted, given); err != nil {
			return made, nil, err
		}
	}
	change, err := d.cluster.SetWriter(d.cmd.Context(), env, provider, writer)
	made.Change = &change
	return made, readable, err
}
