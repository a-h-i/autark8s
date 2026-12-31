// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/credentials"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func dnsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "dns",
		Short: "Say how a cluster writes its DNS",
	}
	writer := &cobra.Command{
		Use:   "writer",
		Short: "Give a cluster what it writes its zones with",
	}
	writer.AddCommand(writerAddCommand())
	cmd.AddCommand(dnsAddCommand(), writer)
	return cmd
}

// writerFlags are what cluster dns writer add is given beside its arguments.
type writerFlags struct {
	identity, credentials string
	same                  bool
}

func writerAddCommand() *cobra.Command {
	var given writerFlags
	cmd := &cobra.Command{
		Use:   "add <cluster> [<provider>]",
		Short: "Give a cluster its DNS writer at a provider, or replace its credentials",
		Long: "Writes the credentials that external-dns and the certificates' DNS-01 solver of the cluster use at the provider to `kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml`, encrypted, and the cluster's files that follow, as `autark8s cluster sync <cluster> --files-only` does. A file that is there is replaced, also one made by hand. The provider can be left out when the cluster writes its zones at one alone.\n\n" +
			"The provider's driver says which credentials it takes. In a terminal the command asks for them, and does not show them as you type. `--credentials` takes them as one JSON or YAML mapping of the driver's names to values, from a file or from stdin. `--same-credentials` copies the project's own, which needs an admin's age key; in production give a cluster credentials of its own, with fewer rights.\n\n" +
			"`--writer` states the identity that sync grants the cluster's zones to, in `dns.writers` of the topology file, whose comments and layout may change. Leave it out for a writer that has its rights already, and for a Route 53 role. With only `--writer`, a cluster that has its credentials keeps them, and the driver can be one too old to say what it takes.\n\n" +
			"It refuses a provider that the cluster writes no zone at, an identity for a driver that can't grant one its zones, and new credentials with a driver too old to say what it takes. It does not ask the provider whether the credentials work.\n\n" +
			"In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. Commit and push the files, and Flux applies them.",
		Example: "  autark8s cluster dns writer add ci main\n" +
			"  autark8s cluster dns writer add ci main --credentials writer.yaml\n" +
			"  secret-tool lookup dns ci | autark8s cluster dns writer add ci main --credentials - --apply\n" +
			"  autark8s cluster dns writer add ci main --writer arn:aws:iam::123456789012:user/autark8s-ci",
		Args:              cobra.RangeArgs(1, 2),
		ValidArgsFunction: completion.Names(completion.Cluster, completion.DNSProvider),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := refuseEmpty(cmd, "writer", "credentials"); err != nil {
				return err
			}
			provider := ""
			if len(args) > 1 {
				provider = args[1]
			}
			return addWriter(cmd, args[0], provider, given)
		},
	}
	addWriterFlags(cmd, &given)
	interact.AddApply(cmd)
	return cmd
}

// addWriterFlags adds the flags that say what a writer is given.
func addWriterFlags(cmd *cobra.Command, given *writerFlags) {
	cmd.Flags().StringVar(&given.identity, "writer", "", "the identity that sync grants the cluster's zones to, in the form the driver takes")
	cmd.Flags().StringVar(&given.credentials, "credentials", "", credentials.Usage)
	cmd.Flags().BoolVar(&given.same, "same-credentials", false, "copy the project's own credentials for the provider")
	cmd.MarkFlagsMutuallyExclusive("credentials", "same-credentials")
	_ = cmd.RegisterFlagCompletionFunc("writer", cobra.NoFileCompletions)
}

// refuseEmpty refuses a flag given with an empty value.
func refuseEmpty(cmd *cobra.Command, flags ...string) error {
	for _, name := range flags {
		if f := cmd.Flags().Lookup(name); f.Changed && f.Value.String() == "" {
			return fmt.Errorf("--%s is empty: give a value, or leave the flag out", name)
		}
	}
	return nil
}

func addWriter(cmd *cobra.Command, cluster, provider string, given writerFlags) error {
	e, err := openEdit(cmd, cluster)
	if err != nil {
		return err
	}
	if err := credentials.Check(e.session, given.credentials); err != nil {
		return err
	}
	if provider == "" {
		if provider, err = e.onlyProvider(); err != nil {
			return err
		}
	}
	was, err := e.cluster.Writer(provider)
	if err != nil {
		return err
	}
	stated, err := e.provider(provider)
	if err != nil {
		return err
	}
	env, err := e.env()
	if err != nil {
		return err
	}
	driver, err := dns.Open(cmd.Context(), env, provider, stated)
	if err != nil {
		return err
	}
	if err := checkGrants(driver, given.identity); err != nil {
		return err
	}

	out := cmd.OutOrStdout()
	writer := model.Writer{Identity: given.identity}
	var files []string
	onlyIdentity := given.identity != "" && was.HasFile && given.credentials == "" && !given.same
	if !onlyIdentity {
		accepted, err := e.accepts(driver, given)
		if err != nil {
			return err
		}
		if writer.Identity == "" {
			if writer.Identity, err = e.askIdentity(provider, was, driver); err != nil {
				return err
			}
		}
		if writer.Credentials, files, err = e.writerCredentials(env, provider, stated, accepted, given); err != nil {
			return err
		}
	}
	change, err := e.cluster.SetWriter(cmd.Context(), env, provider, writer)
	if err != nil {
		return err
	}
	_, plan, err := e.plan()
	if err != nil {
		return err
	}

	warn(cmd, e.project)
	nameRetention(cmd, plan)
	showWriter(cmd, cluster, provider, change)
	e.show(plan)
	saved, err := e.save(plan)
	if err != nil || !saved {
		return err
	}
	warnReadable(cmd, files)
	if change.Was.HasFile && change.Was.Identity == change.Is.Identity {
		return nil
	}
	fmt.Fprintf(out, "next: `autark8s cluster sync %s`, which makes the cluster's zones and grants\n", cluster)
	return nil
}

// checkGrants refuses an identity for a driver that can't grant a writer its zones.
func checkGrants(driver *dns.Driver, identity string) error {
	if identity != "" && !driver.Has(sdk.WriterGrants) {
		return fmt.Errorf("the driver of %s can't grant a writer its zones: give the credentials their rights at the provider, and leave --writer out", driver.Provider)
	}
	return nil
}

// accepts is what the driver takes as new credentials; outside a terminal one of the flags has to give them.
func (e *edit) accepts(driver *dns.Driver, given writerFlags) (dns.Accepted, error) {
	accepted, err := driver.Accepts(e.cmd.Context())
	if err != nil {
		return accepted, err
	}
	if given.credentials == "" && !given.same && !e.session.Terminal() {
		return accepted, errors.New("missing --credentials or --same-credentials: outside a terminal nothing is asked. The driver takes " + accepted.String())
	}
	return accepted, nil
}

// writerCredentials takes the writer's credentials as the flags say, and gives the readable files they came from.
func (e *edit) writerCredentials(env tool.Env, provider string, stated project.DNSProvider, accepted dns.Accepted, given writerFlags) (map[string]string, []string, error) {
	if !given.same {
		return credentials.Read(e.session, accepted, given.credentials)
	}
	fmt.Fprintln(e.cmd.OutOrStdout(), "warning: --same-credentials copies values only: a file that one of them names, such as a token's, is not copied into the cluster")
	copied, err := dns.ProjectCredentials(e.cmd.Context(), env, stated)
	if err == nil {
		copied, err = accepted.Whole(copied)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("the project's credentials for %s: %w", provider, err)
	}
	return copied, nil, nil
}

// warnReadable names the files that still hold the credentials readable.
func warnReadable(cmd *cobra.Command, files []string) {
	for _, file := range files {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: delete %s once you no longer need it: it holds the credentials readable\n", file)
	}
}

// provider is what the project states of the provider.
func (e *edit) provider(name string) (project.DNSProvider, error) {
	settings, err := e.project.Settings()
	if err != nil {
		return project.DNSProvider{}, err
	}
	stated, err := settings.DNS()
	return stated.Providers[name], err
}

// onlyProvider is the provider of the cluster's zones; where they are at several, the person says which.
func (e *edit) onlyProvider() (string, error) {
	written, err := e.cluster.WrittenProviders()
	switch {
	case err != nil:
		return "", err
	case len(written) == 0:
		return "", fmt.Errorf("%s writes no zone: give it one first with `autark8s cluster dns add %s <zone>`", e.cluster.Name(), e.cluster.Name())
	case len(written) == 1:
		return written[0], nil
	}
	var provider string
	v := interact.Arg("provider", "provider, one of "+strings.Join(written, ", "), &provider)
	v.Check = func(answer string) error {
		if !slices.Contains(written, answer) {
			return errors.New("the cluster writes zones at " + strings.Join(written, ", "))
		}
		return nil
	}
	err = e.session.Fill([]interact.Value{v}, nil)
	return provider, err
}

// askIdentity asks for the writer's identity when the driver can grant and the cluster states none, and else says why it does not.
func (e *edit) askIdentity(provider string, was model.StatedWriter, driver *dns.Driver) (identity string, err error) {
	out := e.cmd.OutOrStdout()
	switch {
	case !driver.Has(sdk.WriterGrants):
		fmt.Fprintf(out, "the driver of %s can't grant a writer its zones: give the credentials their rights at the provider\n", provider)
		return "", nil
	case was.Identity != "":
		fmt.Fprintf(out, "dns.writers.%s stays %s: --writer changes it\n", provider, topology.Printable(was.Identity))
		return "", nil
	}
	v := interact.Arg("writer", "writer identity that sync grants the zones to; none for a writer that has its rights already, or a Route 53 role", &identity)
	err = e.session.Offer(v)
	return identity, err
}

// showWriter says what changes of the writer. The credentials are never in it.
func showWriter(cmd *cobra.Command, cluster, provider string, change model.WriterChange) {
	out := cmd.OutOrStdout()
	if change.Credentials {
		action := "create"
		if change.Was.HasFile {
			action = "replace"
		}
		fmt.Fprintf(out, "would %s %s\n", action, change.Is.File)
	}
	if change.Was.Identity == change.Is.Identity {
		return
	}
	instead := ""
	if change.Was.Identity != "" {
		instead = ", in place of " + topology.Printable(change.Was.Identity)
	}
	fmt.Fprintf(out, "would set dns.writers.%s to %s%s in %s\n", provider, topology.Printable(change.Is.Identity), instead, topology.ClusterFile("", cluster))
}
