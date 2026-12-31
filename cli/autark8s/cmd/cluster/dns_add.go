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
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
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
		Long: "Adds `<zone>` to `dns.app_zones` of the cluster, and writes the cluster's files that follow, as `autark8s cluster sync <cluster> --files-only` does. A zone that `dns.zones` in `" + project.File + "` lacks is added there too, as `autark8s dns zone add` does, with its `--parent` when you give one; comments and layout of the changed files may change.\n\n" +
			"When the cluster has no writer at the zone's provider, the command makes it, as `autark8s cluster dns writer add` does: `--writer`, `--credentials` and `--same-credentials` are that command's. A writer file that is there is not asked about, and is replaced only when `--credentials` or `--same-credentials` is given.\n\n" +
			"`--provider` is needed for a new zone when the project has several. A zone that the project states needs neither `--provider` nor `--parent`.\n\n" +
			"It refuses a provider the project does not have, which `autark8s dns provider add` adds, a zone that is stated with another provider or parent, `--parent` when the provider's driver can't make zones, `--writer` when it can't grant one its zones, and what `cluster sync` would refuse of the cluster's DNS.\n\n" +
			"It shows everything it would write before it asks. In a terminal it asks for what is missing, but with `--apply` not for a parent: a new zone then gets the one `--parent` names, or none. Elsewhere it writes nothing without `--apply`. It changes nothing at the provider: run `autark8s cluster sync` next.",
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
	e, err := openEdit(cmd, cluster)
	if err != nil {
		return err
	}
	if err := credentials.Check(e.session, given.writer.credentials); err != nil {
		return err
	}
	settings, err := e.project.Settings()
	if err != nil {
		return err
	}
	provider, known, only, err := e.zoneProvider(settings, zone, given.provider)
	if err != nil {
		return err
	}
	env, err := e.env()
	if err != nil {
		return err
	}
	stated, err := e.provider(provider)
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
		if e.session.Terminal() && !e.session.ApplyGiven() {
			yes, err := e.session.Accept(topology.Printable(zone) + " is not in " + project.File + "; add it?")
			if err != nil || !yes {
				fmt.Fprintln(cmd.ErrOrStderr(), "nothing changed")
				return err
			}
		}
		if given.parent == "" && driver.Has(sdk.Zones) && !e.session.ApplyGiven() {
			ask := interact.Arg("parent", "parent zone to create and delegate it from; none if "+topology.Printable(zone)+" exists already", &given.parent)
			if err := e.session.Offer(ask); err != nil {
				return err
			}
		}
	}

	change, err := settings.AddZone(zone, project.DNSZone{Provider: provider, Parent: given.parent})
	if err != nil {
		return err
	}
	if change.Added {
		e.settings = settings
	}
	appAdded, err := e.cluster.AddAppZone(zone)
	if err != nil {
		return err
	}
	writer, err := e.zoneWriter(env, provider, stated, driver, zone, given.writer)
	if err != nil {
		return err
	}
	_, plan, err := e.plan()
	if err != nil {
		return err
	}

	warn(cmd, e.project)
	nameRetention(cmd, plan)
	if only && !known {
		fmt.Fprintf(cmd.OutOrStdout(), "info: using provider %s (only provider)\n", provider)
	}
	if err := e.showZone(change, appAdded); err != nil {
		return err
	}
	if writer.kept != nil {
		e.nameReused(provider, zone, *writer.kept, driver, given.writer.identity)
	}
	if writer.change != nil {
		if writer.change.Is.Identity != writer.change.Was.Identity {
			e.identity = writer.change.Is.Identity
		}
		showWriter(cmd, cluster, provider, *writer.change)
	}
	return e.saveZone(plan, writer.files)
}

// zoneProvider is the provider of the zone, asked for when a new zone could be at several. known says the project states the zone,
// and only that the provider is the only one.
func (e *edit) zoneProvider(settings *model.Settings, zone, given string) (provider string, known, only bool, err error) {
	stated, err := settings.DNS()
	if err != nil {
		return "", false, false, err
	}
	if is, ok := stated.Zones[zone]; ok {
		if given == "" {
			given = is.Provider
		}
		provider, _, err = settings.ZoneProvider(zone, given)
		return provider, true, false, err
	}
	if err := project.CheckZoneName(zone); err != nil {
		return "", false, false, err
	}
	if has := settings.DNSProviders(); given == "" && len(has) > 1 {
		list := topology.Printable(strings.Join(has, ", "))
		ask := interact.Arg("provider", "provider ("+list+")", &given)
		ask.Check = func(answer string) error {
			if !slices.Contains(has, answer) {
				return fmt.Errorf("the project has %s", list)
			}
			return nil
		}
		if given == "" && !e.session.Terminal() {
			return "", false, false, fmt.Errorf("missing --provider: the project has %s", list)
		}
		if err := e.session.Fill([]interact.Value{ask}, nil); err != nil {
			return "", false, false, err
		}
	}
	provider, only, err = settings.ZoneProvider(zone, given)
	return provider, false, only, err
}

// madeWriter is what cluster dns add does to the writer: nothing when change is nil.
type madeWriter struct {
	kept   *model.StatedWriter // the writer whose file stays
	change *model.WriterChange
	files  []string // the readable files the credentials came from
}

// zoneWriter gives the cluster what its writer at the provider lacks, or what the flags replace.
func (e *edit) zoneWriter(env tool.Env, provider string, stated project.DNSProvider, driver *dns.Driver, zone string, given writerFlags) (madeWriter, error) {
	var made madeWriter
	was, err := e.cluster.Writer(provider)
	if err != nil {
		return made, err
	}
	replaces := given.credentials != "" || given.same
	if was.HasFile && !replaces {
		made.kept = &was
		if given.identity == "" {
			return made, nil
		}
	}
	writer := model.Writer{Identity: given.identity}
	if !was.HasFile || replaces {
		accepted, err := e.accepts(driver, given)
		if err != nil {
			return made, err
		}
		if !was.HasFile {
			fmt.Fprintf(e.cmd.OutOrStdout(), "%s has no writer for %s; set up %s\n", e.cluster.Name(), provider, was.File)
			if writer.Identity == "" {
				if writer.Identity, err = e.askIdentity(provider, was, driver); err != nil {
					return made, err
				}
			}
		}
		if writer.Credentials, made.files, err = e.writerCredentials(env, provider, stated, accepted, given); err != nil {
			return made, err
		}
	}
	change, err := e.cluster.SetWriter(e.cmd.Context(), env, provider, writer)
	made.change = &change
	return made, err
}

// nameReused says that the writer's file stays, and what sync does with the zone and the identity.
func (e *edit) nameReused(provider, zone string, was model.StatedWriter, driver *dns.Driver, identity string) {
	out := e.cmd.OutOrStdout()
	fmt.Fprintf(out, "info: reusing writer %s\n", was.File)
	switch {
	case identity != "" || !driver.Has(sdk.WriterGrants):
	case was.Identity != "":
		fmt.Fprintf(out, "info: dns.writers.%s is %s; sync grants it %s\n", provider, topology.Printable(was.Identity), topology.Printable(zone))
	default:
		fmt.Fprintf(out, "info: dns.writers.%s is not stated, so sync grants %s to nobody: --writer <identity> states it, here or on `autark8s cluster dns writer add %s %s`\n",
			provider, topology.Printable(zone), e.cluster.Name(), provider)
	}
}

// showZone prints what the zone changes in the project file and the topology file, and what a person should know of it.
func (e *edit) showZone(change model.ZoneChange, appAdded bool) error {
	out, cluster, zone := e.cmd.OutOrStdout(), e.cluster.Name(), topology.Printable(change.Name)
	switch {
	case change.Added:
		if change.ParentAdded {
			report.ParentAdded(out, change.Zone.Parent, change.Zone.Provider)
		}
		report.ZoneAdded(out, change.Name, change.Zone)
		if change.Zone.Parent == "" {
			fmt.Fprintf(out, "info: make sure %s exists at %s before %s is synced\n", zone, change.Zone.Provider, cluster)
		}
	default:
		others, err := e.cluster.ClustersNaming(change.Name)
		if err != nil {
			return err
		}
		shared := ""
		if len(others) > 0 {
			shared = "; shared with: " + strings.Join(others, ", ")
		}
		fmt.Fprintf(out, "info: %s is already in %s (%s%s)\n", zone, project.File, report.Zone(change.Zone), shared)
		if len(others) > 0 {
			fmt.Fprintf(out, "info: each cluster keeps its own records with the owner ID %s\n", entail.Owner(cluster, change.Zone.Provider))
		}
	}
	if !appAdded {
		fmt.Fprintf(out, "info: %s has %s in dns.app_zones already\n", cluster, zone)
		return nil
	}
	fmt.Fprintf(out, "would add %s to dns.app_zones in %s\n", zone, topology.ClusterFile("", cluster))
	return nil
}

// saveZone shows the files that follow, saves once the person agrees, and says what comes next.
func (e *edit) saveZone(plan entail.Plan, readable []string) error {
	e.show(plan)
	saved, err := e.save(plan)
	if err != nil || !saved {
		return err
	}
	credentials.WarnReadable(e.cmd.ErrOrStderr(), readable)
	fmt.Fprintf(e.cmd.OutOrStdout(), "next: `autark8s cluster sync %s`, which makes the cluster's zones and grants\n", e.cluster.Name())
	return nil
}
