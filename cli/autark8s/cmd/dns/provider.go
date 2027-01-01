// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/credentials"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/homepath"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// providerFlags are what dns provider add is given beside the name.
type providerFlags struct {
	driver, image, credentials string
	settings                   []string
	domain                     domain
}

// domain is what the command does with dns.infra: nothing, unless set.
type domain struct {
	set          bool
	zone, parent string
}

func providerAddCommand() *cobra.Command {
	var given providerFlags
	cmd := &cobra.Command{
		Use:   "add <name>",
		Short: "Add a DNS provider with its driver and credentials, or replace one",
		Long: "Adds `<name>` to `dns.providers` in `" + project.File + "`, writes the project's credentials for it to `dns/<name>.sops.yaml`, encrypted, and pins its driver in `mise.toml` and `mise.lock`. A provider that is there is replaced whole, settings and credentials: what you leave out is dropped.\n\n" +
			"`--driver` is one that autark8s publishes, " + strings.Join(entail.PlatformDrivers(), ", ") + ", or one of your own, which `mise.toml` pins already and which needs `--image`. mise installs the driver, and the driver says which settings and credentials it takes. " +
			"In a terminal the command asks for them, and does not show the credentials as you type. Elsewhere give each setting with `--setting`, and the credentials with `--credentials`, as one JSON or YAML mapping of the driver's names to values, from a file or from stdin. Never put a credential in `--setting`: the shell keeps it.\n\n" +
			"`--infra-zone` and `--infra-parent` also have the provider serve the project's domain, and `--set-infra` alone does that for the zone that is stated. Without them, a terminal asks about the domain while no provider serves it, and a script leaves it as it is. `autark8s dns infra set` changes it later.\n\n" +
			"It refuses a credentials file that another provider uses, a driver too old to say what it takes, `--infra-parent` when the driver can't make zones, and a driver that can't do what a cluster uses the provider for. It does not ask the provider whether the credentials work.\n\n" +
			"In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`.",
		Example: "  autark8s dns provider add main --driver route53\n" +
			"  autark8s dns provider add main --driver route53 --setting region=eu-central-1 --infra-zone infra.example.com --credentials admin.yaml\n" +
			"  secret-tool lookup dns admin | autark8s dns provider add corp --driver rfc2136 --setting server=198.51.100.53 --set-infra --credentials - --apply\n" +
			"  autark8s dns provider add acme --driver acme --image registry.example.com/acme/adi-driver-acme",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completion.Names(completion.DNSProvider),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := refuseEmpty(cmd, "leave the flag out", "driver", "image", "credentials", "infra-zone", "infra-parent"); err != nil {
				return err
			}
			given.domain.set = given.domain.set || given.domain.zone != "" || given.domain.parent != ""
			a := &providerAdd{cmd: cmd, session: interact.New(cmd), name: args[0], given: given, domain: given.domain}
			return a.run()
		},
	}
	cmd.Flags().StringVar(&given.driver, "driver", "", "the driver that speaks to the provider, such as route53")
	cmd.Flags().StringArrayVar(&given.settings, "setting", nil, "a setting of the driver, as key=value; repeat it for each one")
	cmd.Flags().StringVar(&given.image, "image", "", "the repository of the driver's image, without a tag; needed for a driver of your own")
	cmd.Flags().StringVar(&given.credentials, "credentials", "", credentials.Usage)
	cmd.Flags().StringVar(&given.domain.zone, "infra-zone", "", "the domain the clusters' names are under, which this provider is to serve, such as infra.example.com")
	cmd.Flags().StringVar(&given.domain.parent, "infra-parent", "", "the zone above the domain that sync delegates it from, such as example.com")
	cmd.Flags().BoolVar(&given.domain.set, "set-infra", false, "have this provider serve the project's domain")
	_ = cmd.RegisterFlagCompletionFunc("driver", cobra.FixedCompletions(entail.PlatformDrivers(), cobra.ShellCompDirectiveNoFileComp))
	for _, flag := range []string{"setting", "image", "infra-zone", "infra-parent"} {
		_ = cmd.RegisterFlagCompletionFunc(flag, cobra.NoFileCompletions)
	}
	interact.AddApply(cmd)
	return cmd
}

// providerAdd is one run of dns provider add. Until its save, nothing in the project changes.
type providerAdd struct {
	cmd     *cobra.Command
	session *interact.Session
	name    string
	given   providerFlags

	root     string
	project  *model.Project
	settings *model.Settings
	// files are the ones the command writes beside the project file, held from the start so that a save sees every change since.
	files *model.Files
	was   project.DNS

	provider project.DNSProvider
	domain   domain
}

func (a *providerAdd) run() error {
	settings, err := parseSettings(a.given.settings)
	if err != nil {
		return err
	}
	if err := credentials.Check(a.session, a.given.credentials); err != nil {
		return err
	}
	if err := a.open(); err != nil {
		return err
	}
	if err := a.askDriver(); err != nil {
		return err
	}
	if !a.lacksZone() {
		if err := a.try(a.domain); err != nil {
			return err
		}
	}
	env, err := tool.For(a.root)
	if err != nil {
		return err
	}
	installed, err := dns.Install(a.cmd.Context(), env, a.provider.Driver, func() {
		fmt.Fprintf(a.cmd.ErrOrStderr(), "installing %s with mise...\n", dns.Executable(a.provider.Driver))
	})
	if err != nil {
		return err
	}
	driver, err := dns.Find(a.cmd.Context(), installed.Env, a.name, a.provider.Driver)
	if err != nil {
		return err
	}
	driver.Chosen = installed.Pinned != ""
	values, files, err := a.askWhatItTakes(driver, settings)
	if err != nil {
		return err
	}
	if err := a.askDomain(driver); err != nil {
		return err
	}
	return a.write(env, installed, driver, values, files)
}

// parseSettings reads --setting. Its error does not show what was given, which can hold a credential.
func parseSettings(given []string) (map[string]string, error) {
	settings := map[string]string{}
	for _, entry := range given {
		key, value, ok := strings.Cut(entry, "=")
		if !ok || key == "" || value == "" {
			return nil, errors.New("--setting: give each one as key=value")
		}
		if _, twice := settings[key]; twice {
			return nil, fmt.Errorf("--setting: %s is given twice", printable.Text(key))
		}
		settings[key] = value
	}
	return settings, nil
}

func (a *providerAdd) open() (err error) {
	if a.root, err = flags.ProjectRoot(a.cmd); err != nil {
		return err
	}
	a.project = model.Open(a.root)
	if a.settings, err = a.project.Settings(); err != nil {
		return err
	}
	if a.was, err = a.settings.DNS(); err != nil {
		return err
	}
	a.provider.Credentials = project.DNSCredentialsPath(a.name)
	a.files = a.project.NewFiles()
	for _, rel := range []string{project.File, "mise.toml", "mise.lock", a.provider.Credentials} {
		if _, err := a.files.Text(filepath.Join(a.root, rel)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (a *providerAdd) askDriver() error {
	published := entail.PlatformDrivers()
	driver := interact.Flag(a.cmd, "driver", "driver: "+strings.Join(published, ", ")+", or one of your own")
	if err := a.session.Fill([]interact.Value{driver}, nil); err != nil {
		return err
	}
	a.provider.Driver, _ = a.cmd.Flags().GetString("driver")
	if !slices.Contains(published, a.provider.Driver) {
		image := interact.Flag(a.cmd, "image", "repository of the image of "+printable.Text(a.provider.Driver)+", without a tag")
		if err := a.session.Fill([]interact.Value{image}, nil); err != nil {
			return fmt.Errorf("%w: %s is not one of the drivers that autark8s publishes, so a cluster needs to know its image", err, printable.Text(a.provider.Driver))
		}
	}
	a.provider.Image, _ = a.cmd.Flags().GetString("image")
	return nil
}

// lacksZone says that the domain is to be set and neither the flags nor the project name it.
func (a *providerAdd) lacksZone() bool {
	return a.domain.set && a.domain.zone == "" && a.was.Infra.Zone == ""
}

// try refuses what the project can't state of the provider and the domain, on a copy of the settings.
func (a *providerAdd) try(d domain) error {
	settings, err := model.Open(a.root).Settings()
	if err != nil {
		return err
	}
	if _, err := settings.SetProvider(a.name, a.provider); err != nil {
		return err
	}
	if d.set {
		_, err = settings.SetInfra(d.zone, a.name, d.parent)
	}
	return err
}

// askWhatItTakes gets the settings and the credentials the driver takes. Without a terminal one error names all that is missing.
func (a *providerAdd) askWhatItTakes(driver *dns.Driver, given map[string]string) (values map[string]string, files []string, err error) {
	ctx, out := a.cmd.Context(), a.cmd.OutOrStdout()
	takes, err := driver.Settings(ctx) // first: its refusal of an old driver is the one about a provider
	if err != nil {
		return nil, nil, err
	}
	accepted, err := driver.Accepts(ctx)
	if err != nil {
		return nil, nil, err
	}
	fmt.Fprintf(out, "using %s %s: %s\n", dns.Executable(driver.Name), printable.Text(driver.Version), driver.Path)
	if a.provider.Settings, err = takes.Parse(given); err != nil {
		return nil, nil, err
	}
	if a.session.Terminal() {
		if err := a.askSettings(takes); err != nil {
			return nil, nil, err
		}
	}
	missing := takes.Missing(a.provider.Settings)
	if len(missing) == 0 {
		if err := a.use(driver); err != nil {
			return nil, nil, err
		}
	}
	if !a.session.Terminal() {
		if a.lacksZone() {
			missing = append(missing, "--infra-zone")
		}
		if a.given.credentials == "" {
			missing = append(missing, "--credentials, of which the driver takes "+accepted.String())
		}
	}
	var lacks error
	if len(missing) > 0 {
		lacks = errors.New("missing " + strings.Join(missing, "; "))
	}
	if a.session.Terminal() || a.given.credentials != "" {
		values, files, err = credentials.Read(a.session, accepted, a.given.credentials)
	}
	return values, files, errors.Join(lacks, err)
}

// use gives the driver the settings, says what it can't do, and refuses a parent for the domain when it can't make zones.
func (a *providerAdd) use(driver *dns.Driver) error {
	if err := driver.Use(a.cmd.Context(), a.provider.Settings); err != nil {
		return err
	}
	out := a.cmd.OutOrStdout()
	if !driver.Has(sdk.Zones) {
		if a.domain.parent != "" {
			return fmt.Errorf("the driver of %s %w: make the zone of your domain there yourself and omit --infra-parent", a.name, dns.ErrNoZones)
		}
		fmt.Fprintf(out, "info: %s can't make zones: make each zone at %s yourself\n", dns.Executable(driver.Name), a.name)
	}
	if !driver.Has(sdk.WriterGrants) {
		fmt.Fprintf(out, "info: %s can't grant a cluster's writer its zones: give its credentials their rights at %s yourself\n", dns.Executable(driver.Name), a.name)
	}
	return nil
}

// askSettings asks for the settings that are not given. What is optional is asked for only when no setting was given.
func (a *providerAdd) askSettings(takes dns.Settings) error {
	offer := len(a.provider.Settings) == 0
	for _, s := range takes.All() {
		if _, ok := a.provider.Settings[s.GetName()]; ok || !s.GetRequired() && !offer {
			continue
		}
		if err := a.askSetting(s); err != nil {
			return err
		}
	}
	return nil
}

func (a *providerAdd) askSetting(s *adiv1.Setting) error {
	name, prompt, answer := printable.Text(s.GetName()), printable.Text(s.GetName()+", "+s.GetHelp()), ""
	if s.GetDataType() == sdk.MultilineText {
		prompt += " (path of a file that holds it)"
	}
	v := interact.Arg(name, prompt, &answer)
	v.Check = func(text string) error {
		if s.GetDataType() == sdk.MultilineText {
			raw, err := os.ReadFile(homepath.Expand(text))
			if err != nil {
				return err
			}
			text = string(raw)
		}
		value, err := dns.ParseSetting(s, text)
		if err == nil {
			a.provider.Settings[s.GetName()] = value
		}
		return err
	}
	if s.GetRequired() {
		return a.session.Fill([]interact.Value{v}, nil)
	}
	return a.session.Offer(v)
}

// askDomain asks a terminal about the domain of a project that no provider serves yet, unless the flags say.
func (a *providerAdd) askDomain(driver *dns.Driver) error {
	if !a.session.Terminal() {
		return nil
	}
	asked := a.was.Infra.Provider == "" && !a.domain.set && !a.cmd.Flags().Changed("set-infra")
	if asked {
		yes, err := a.session.Accept("have " + a.name + " serve the project's domain, dns.infra?")
		if err != nil || !yes {
			return err
		}
		a.domain.set = true
	}
	if asked || a.lacksZone() {
		zone := interact.Arg("infra-zone", "domain the clusters' names are under, such as infra.example.com", &a.domain.zone)
		zone.Check = func(answer string) error { return a.try(domain{set: true, zone: answer, parent: a.domain.parent}) }
		var err error
		if stated := a.was.Infra.Zone; stated != "" {
			zone.Prompt = "domain the clusters' names are under, in place of " + printable.Text(stated)
			err = a.session.Offer(zone)
		} else {
			err = a.session.Fill([]interact.Value{zone}, nil)
		}
		if err != nil {
			return err
		}
	}
	if !asked || !driver.Has(sdk.Zones) || a.was.Infra.Parent != "" {
		return nil
	}
	parent := interact.Arg("infra-parent", "zone above the domain that sync is to make and delegate it from; none when the domain's zone exists", &a.domain.parent)
	parent.Check = func(answer string) error { return a.try(domain{set: true, zone: a.domain.zone, parent: answer}) }
	return a.session.Offer(parent)
}

// write shows what changes, and writes it once the person agrees.
func (a *providerAdd) write(env tool.Env, installed dns.Installed, driver *dns.Driver, values map[string]string, readable []string) error {
	change, err := a.settings.SetProvider(a.name, a.provider)
	if err != nil {
		return err
	}
	stated, err := a.settings.DNS()
	if err != nil {
		return err
	}
	for _, user := range change.Users {
		if err := driver.CheckServes(stated, user); err != nil {
			return err
		}
	}
	var infra model.InfraChange
	if a.domain.set {
		if infra, err = a.settings.SetInfra(a.domain.zone, a.name, a.domain.parent); err != nil {
			return err
		}
	}
	sealed, err := dns.SealProjectCredentials(a.cmd.Context(), env, a.provider, values)
	if err != nil {
		return err
	}
	for _, name := range []string{"mise.lock", "mise.toml"} { // the pin last: with it, a run takes the driver as installed and locked
		if text, ok := installed.Files[name]; ok {
			a.files.Put(filepath.Join(a.root, name), text)
		}
	}

	report.Elsewhere(a.cmd.ErrOrStderr(), a.project)
	a.showPin(installed)
	a.showProvider(change)
	a.files.Put(filepath.Join(a.root, a.provider.Credentials), sealed)
	showInfra(a.cmd, infra)
	a.showDomain(infra)
	if err := a.warnParent(driver); err != nil {
		return err
	}

	yes, err := a.session.Confirm("make these changes?", "nothing changed")
	if err != nil || !yes {
		return err
	}
	saved, err := a.files.Save()
	report.Saved(a.cmd.OutOrStdout(), a.root, saved)
	if err == nil {
		err = a.settings.Save()
	}
	if err != nil {
		if saved.Empty() {
			return fmt.Errorf("%w\nnothing changed", err)
		}
		return fmt.Errorf("%w\n%s does not state the provider yet: run the same command again", err, project.File)
	}
	fmt.Fprintf(a.cmd.OutOrStdout(), "changed %s\n", project.File)
	credentials.WarnReadable(a.cmd.ErrOrStderr(), readable)
	a.next(change, infra)
	return nil
}

func (a *providerAdd) showPin(installed dns.Installed) {
	var changed []string
	for _, path := range a.files.Changes().Changed {
		changed = append(changed, report.Path(a.root, path))
	}
	if len(changed) == 0 {
		return
	}
	slices.Sort(changed)
	slices.Reverse(changed) // mise.toml first
	fmt.Fprintf(a.cmd.OutOrStdout(), "would update %s (%s)\n", strings.Join(changed, " and "), strings.TrimSpace(dns.Executable(a.provider.Driver)+" "+installed.Pinned))
}

// showProvider prints what the provider states, and what it no longer does.
func (a *providerAdd) showProvider(change model.ProviderChange) {
	out, key := a.cmd.OutOrStdout(), "dns.providers."+a.name
	action := "create"
	if _, err := a.files.Text(filepath.Join(a.root, a.provider.Credentials)); err == nil {
		action = "replace"
	}
	fmt.Fprintf(out, "would %s %s\n", action, a.provider.Credentials)
	if was := change.Was.Credentials; change.Replaced && was != a.provider.Credentials {
		fmt.Fprintf(out, "info: %s uses %s now, and %s is still there\n", a.name, a.provider.Credentials, printable.Text(was))
	}
	if !change.Replaced {
		fmt.Fprintf(out, "would add %s to %s\n", key, project.File)
	}
	show(a.cmd, key+".driver", change.Was.Driver, change.Is.Driver)
	names := slices.Concat(slices.Collect(maps.Keys(change.Was.Settings)), slices.Collect(maps.Keys(change.Is.Settings)))
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		showOptional(a.cmd, key+".settings."+printable.Text(name), text(change.Was.Settings[name]), text(change.Is.Settings[name]))
	}
	show(a.cmd, key+".credentials", change.Was.Credentials, change.Is.Credentials)
	showOptional(a.cmd, key+".image", change.Was.Image, change.Is.Image)
}

// text is a setting's value for a person; empty for none.
func text(value any) string {
	if value == nil {
		return ""
	}
	return printable.Text(fmt.Sprint(value))
}

// showOptional is show for what a change can also take out.
func showOptional(cmd *cobra.Command, key, was, is string) {
	if was != "" && is == "" {
		fmt.Fprintf(cmd.OutOrStdout(), "would remove %s, which was %s\n", key, printable.Text(was))
		return
	}
	show(cmd, key, was, is)
}

// showDomain says what the domain needs beside this command.
func (a *providerAdd) showDomain(infra model.InfraChange) {
	out := a.cmd.OutOrStdout()
	switch {
	case !a.domain.set && a.was.Infra.Provider == "":
		fmt.Fprintf(out, "info: no provider serves the project's domain: `autark8s dns infra set --zone <domain> --provider %s` has this one do it\n", a.name)
	case a.domain.set && infra.Parent == "":
		fmt.Fprintf(out, "info: make sure %s exists at %s and is delegated before the first cluster sync\n", infra.Zone, a.name)
	}
}

// warnParent says that the domain's parent has no use, when this provider serves the domain and its driver can't make zones.
func (a *providerAdd) warnParent(driver *dns.Driver) error {
	stated, err := a.settings.DNS()
	if err != nil {
		return err
	}
	if infra := stated.Infra; infra.Provider == a.name && infra.Parent != "" && !driver.Has(sdk.Zones) {
		fmt.Fprintf(a.cmd.ErrOrStderr(), "warning: %s can't make zones, so cluster sync will not make %s at %s or delegate it from %s: make the zone and its delegation by hand\n", dns.Executable(driver.Name), infra.Zone, a.name, infra.Parent)
	}
	return nil
}

// next names what to run after the change: a sync of each cluster whose files follow from it, or the first use of the provider.
func (a *providerAdd) next(change model.ProviderChange, infra model.InfraChange) {
	out := a.cmd.OutOrStdout()
	otherDriver := change.Was.Driver != change.Is.Driver
	sync := infra.Clusters
	if otherDriver || change.Was.Image != change.Is.Image || !maps.Equal(change.Was.Settings, change.Is.Settings) {
		for _, user := range change.Users {
			sync = append(sync, user.Cluster)
			if change.Replaced && otherDriver && user.Writer.HasFile {
				fmt.Fprintf(out, "next: `autark8s cluster dns writer add %s %s`: its credentials are the old driver's\n", user.Cluster, a.name)
			}
		}
	}
	slices.Sort(sync)
	for _, cluster := range slices.Compact(sync) {
		fmt.Fprintf(out, "next: `autark8s cluster sync %s`\n", cluster)
	}
	if !change.Replaced && len(sync) == 0 {
		fmt.Fprintf(out, "next: add a cluster with `autark8s cluster add <cluster>`, or an app zone with `autark8s dns zone add <zone> --provider %s`\n", a.name)
	}
}
