// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package completion offers a project's own names, and the words the CLI takes, when the shell completes a command's line.
package completion

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/internal/component"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/hetzner"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Kind lists the names of one sort that a command of the project at root takes.
type Kind func(root string) ([]string, error)

// Cluster is the kind of a cluster's name.
var Cluster Kind = func(root string) ([]string, error) { return model.Open(root).Clusters() }

// Host is the kind of a host's name.
var Host Kind = func(root string) ([]string, error) { return model.Open(root).Hosts() }

// Component is the kind of a component's name, each with its summary.
var Component Kind = components

// Admin is the kind of an admin's name.
var Admin Kind = admins

// DNSProvider is the kind of a DNS provider's name.
var DNSProvider Kind = dnsProviders

// SlackAddable is the kind of a tenant that can get a place for its Slack webhook.
var SlackAddable = slackNames(func(s entail.Slack, name string) bool {
	return slices.Contains(s.Tenants.All, name) && !s.HasPlace(name) && s.OwnConfig(name) == ""
})

// SlackRemovable is the kind of a name whose Slack webhook can be taken out.
var SlackRemovable = slackNames(func(s entail.Slack, name string) bool { return s.HasPlace(name) && s.OwnConfig(name) == "" })

// SlackListed is the kind of a tenant, or of a name that has a Slack webhook.
var SlackListed = slackNames(func(entail.Slack, string) bool { return true })

// DNSZone is the kind of the name of a zone of dns.zones.
var DNSZone Kind = dnsZones

// Root is the kind of an OpenTofu root, by its path under tofu/.
var Root Kind = tofu.Roots

// Switch is the kind of a vSwitch's name, for every vSwitch whose file is valid.
var Switch = switches(func(_, _ string, v *model.VSwitch) error { return readable(v) })

// SyncableSwitch is the kind of the name of a vSwitch that sync takes.
var SyncableSwitch = switches(func(_, name string, v *model.VSwitch) error { return hetzner.CheckSyncable(name, v) })

// DeletableSwitch is the kind of the name of a vSwitch that delete takes.
var DeletableSwitch = switches(checkDeletable)

// offered matches names of parts between slashes that no shell reads as code, none a flag, `.`, `..` or empty.
var offered = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.@-]*(/[A-Za-z0-9_][A-Za-z0-9_.@-]*)*$`)

// AddSignals completes a command's cluster, then the signals its file does not list.
var AddSignals = signals(false)

// RemoveSignals completes a command's cluster, then the signals its file lists.
var RemoveSignals = signals(true)

// AddIssuers completes a command's cluster, then the project's certificate issuers that its file does not list.
var AddIssuers = clusterThen(func(root string, c topology.Cluster) ([]string, error) {
	declared, err := issuers(root)
	if err != nil {
		return nil, err
	}
	listed, err := c.CertificateIssuers()
	return slices.DeleteFunc(declared, func(name string) bool { return slices.Contains(listed, name) }), err
})

// RemoveIssuers completes a command's cluster, then the certificate issuers its file lists.
var RemoveIssuers = clusterThen(func(_ string, c topology.Cluster) ([]string, error) { return c.CertificateIssuers() })

// DefaultIssuer completes a command's cluster, then one of the certificate issuers its file lists.
func DefaultIssuer(cmd *cobra.Command, args []string, typed string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(args) > 1 {
		return nil, cobra.ShellCompDirectiveDefault
	}
	return RemoveIssuers(cmd, args, typed)
}

// RetentionScope is the kind of what has periods: all clusters, the hosts or a cluster.
var RetentionScope Kind = func(root string) ([]string, error) {
	clusters, err := model.Open(root).Clusters()
	return slices.Compact(slices.Sorted(slices.Values(append(clusters, topology.AllClusters, topology.HostsTenant)))), err
}

// AddToSwitch completes a command's vSwitch, then the clusters that are on none.
var AddToSwitch = switchClusters(Switch, func(root, _ string) ([]string, error) { return freeClusters(root) })

// AddBlocks completes a command's vSwitch that lists a cluster, then the cluster, and nothing for the blocks.
var AddBlocks = blocks(false)

// RemoveBlocks completes a command's vSwitch that lists a cluster, then the cluster, then the blocks it has.
var RemoveBlocks = blocks(true)

// RemoveFromSwitch completes a command's vSwitch that lists a cluster, then the clusters on it.
var RemoveFromSwitch = switchClusters(switches(checkHasClusters), clustersOn)

type lineKey struct{}

// WithLine returns ctx with line, the words the process was started with, the last being the one to complete.
func WithLine(ctx context.Context, line []string) context.Context {
	return context.WithValue(ctx, lineKey{}, line)
}

// afterDash reports whether `--` stands before the word to complete, which Cobra does not tell.
func afterDash(cmd *cobra.Command) bool {
	line, _ := cmd.Context().Value(lineKey{}).([]string)
	return len(line) > 0 && slices.Contains(line[:len(line)-1], "--")
}

// Names completes a command's arguments with the names of one kind each, in order, and leaves those past them to the shell.
func Names(kinds ...Kind) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if len(args) >= len(kinds) || afterDash(cmd) {
			return nil, cobra.ShellCompDirectiveDefault
		}
		return offer(cmd, kinds[len(args)])
	}
}

// Repeated completes every argument of a command with the names of kind that the line does not have yet.
func Repeated(kind Kind) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if afterDash(cmd) {
			return nil, cobra.ShellCompDirectiveDefault
		}
		names, directive := offer(cmd, kind)
		return slices.DeleteFunc(names, func(name string) bool { return slices.Contains(args, name) }), directive
	}
}

// Value completes a flag's value with the names of kind, whatever arguments are typed.
func Value(kind Kind) cobra.CompletionFunc {
	return func(cmd *cobra.Command, _ []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		return offer(cmd, kind)
	}
}

// Words completes a flag's value with words of the CLI's own, in a project or outside one.
func Words[T ~string](words ...T) cobra.CompletionFunc {
	return func(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
		offers := make([]cobra.Completion, len(words))
		for i, word := range words {
			offers[i] = cobra.Completion(word)
		}
		return offers, cobra.ShellCompDirectiveNoFileComp
	}
}

// Unused completes a repeated flag as complete does, without the values the flag already has.
func Unused(flag string, complete cobra.CompletionFunc) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, typed string) ([]cobra.Completion, cobra.ShellCompDirective) {
		offers, directive := complete(cmd, args, typed)
		given := cmd.Flags().Lookup(flag).Value.(pflag.SliceValue).GetSlice()
		return slices.DeleteFunc(offers, func(offer string) bool { return slices.Contains(given, offer) }), directive
	}
}

// AppZones completes a command's cluster, then the zones in its dns.app_zones.
func AppZones(cmd *cobra.Command, args []string, typed string) ([]cobra.Completion, cobra.ShellCompDirective) {
	switch {
	case afterDash(cmd):
		return nil, cobra.ShellCompDirectiveDefault
	case len(args) == 0:
		return offer(cmd, Cluster)
	case len(args) == 1:
		return ofCluster(cmd, args, func(c topology.Cluster) []string { return c.DNS.AppZones })
	}
	return nil, cobra.ShellCompDirectiveNoFileComp
}

// Pool completes a flag's value with the node pools of the cluster that is the command's first argument.
func Pool(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	return ofCluster(cmd, args, func(c topology.Cluster) []string { return c.Pools })
}

// Node completes a flag's value with the VMs of the cluster that is the command's first argument.
func Node(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	return ofCluster(cmd, args, func(c topology.Cluster) []string {
		var names []string
		for _, n := range c.Nodes {
			names = append(names, n.Name)
		}
		return names
	})
}

// ControlPlane completes a flag's value with the control planes of the cluster that is the command's first argument.
func ControlPlane(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	return ofCluster(cmd, args, func(c topology.Cluster) []string {
		var names []string
		for _, n := range c.Nodes {
			if n.ControlPlane {
				names = append(names, n.Name)
			}
		}
		return names
	})
}

// ofCluster offers what names reads from the file of the cluster that is the first argument.
func ofCluster(cmd *cobra.Command, args []string, names func(topology.Cluster) []string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(args) == 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return offer(cmd, func(root string) ([]string, error) {
		c, err := readCluster(root, args[0])
		if err != nil {
			return nil, err
		}
		return names(c), nil
	})
}

// VM completes a flag's value with the VMs, as <cluster>/<vm>, on the host that is the command's first argument.
func VM(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(args) == 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return offer(cmd, func(root string) ([]string, error) { return vmsOn(root, args[0]) })
}

// Move completes a flag's value, <cluster>/<vm>=<host>: first as VM does, then with the project's other hosts.
func Move(cmd *cobra.Command, args []string, typed string) ([]cobra.Completion, cobra.ShellCompDirective) {
	vm, _, named := strings.Cut(typed, "=")
	if !named {
		vms, directive := VM(cmd, args, typed)
		for i := range vms {
			vms[i] += "="
		}
		return vms, directive | cobra.ShellCompDirectiveNoSpace
	}
	hosts, directive := offer(cmd, Host)
	hosts = slices.DeleteFunc(hosts, func(host string) bool { return slices.Contains(args, host) })
	for i := range hosts {
		hosts[i] = vm + "=" + hosts[i]
	}
	return hosts, directive
}

// signals completes a cluster, then those signals its file lists or not, as listed says, none twice.
func signals(listed bool) cobra.CompletionFunc {
	return clusterThen(func(_ string, c topology.Cluster) ([]string, error) {
		sent, err := c.Signals()
		return slices.DeleteFunc(topology.SignalNames(), func(s string) bool { return slices.Contains(sent, s) != listed }), err
	})
}

// clusterThen completes a cluster, then what names gives for it, none twice.
func clusterThen(names func(root string, c topology.Cluster) ([]string, error)) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if afterDash(cmd) {
			return nil, cobra.ShellCompDirectiveDefault
		}
		if len(args) == 0 {
			return offer(cmd, Cluster)
		}
		return offer(cmd, func(root string) ([]string, error) {
			c, err := readCluster(root, args[0])
			if err != nil {
				return nil, err
			}
			offered, err := names(root, c)
			return slices.DeleteFunc(offered, func(name string) bool { return slices.Contains(args[1:], name) }), err
		})
	}
}

// SetRetention completes a scope, then the signals it keeps, each up to its period, none twice.
func SetRetention(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	switch {
	case afterDash(cmd):
		return nil, cobra.ShellCompDirectiveDefault
	case len(args) == 0:
		return offer(cmd, RetentionScope)
	}
	signals := topology.SignalNames()
	if args[0] == topology.HostsTenant {
		signals = topology.HostSignals()
	}
	var offers []cobra.Completion
	for _, signal := range signals {
		if !slices.ContainsFunc(args[1:], func(arg string) bool { return strings.HasPrefix(arg, signal+"=") }) {
			offers = append(offers, signal+"=")
		}
	}
	return offers, cobra.ShellCompDirectiveNoFileComp | cobra.ShellCompDirectiveNoSpace
}

// UnsetRetention completes a scope, then the signals it states a period for, none twice.
func UnsetRetention(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	switch {
	case afterDash(cmd):
		return nil, cobra.ShellCompDirectiveDefault
	case len(args) == 0:
		return offer(cmd, RetentionScope)
	}
	return offer(cmd, func(root string) ([]string, error) {
		stated, err := statedRetention(root, args[0])
		return slices.DeleteFunc(slices.Sorted(maps.Keys(stated)), func(signal string) bool { return slices.Contains(args[1:], signal) }), err
	})
}

// statedRetention is the periods the scope states, when the file that holds them is plain.
func statedRetention(root, scope string) (topology.Retention, error) {
	if scope != topology.AllClusters && scope != topology.HostsTenant {
		c, err := readCluster(root, scope)
		if err != nil {
			return nil, err
		}
		return c.Retention()
	}
	if err := plain(filepath.Join(root, project.File)); err != nil {
		return nil, err
	}
	clusters, hosts, err := project.ReadRetention(root)
	if scope == topology.HostsTenant {
		return hosts, err
	}
	return clusters, err
}

// blocks completes a vSwitch and a cluster on it, then, as has says, the cluster's blocks, none twice.
func blocks(has bool) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, typed string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if len(args) < 2 {
			return RemoveFromSwitch(cmd, args, typed)
		}
		if afterDash(cmd) {
			return nil, cobra.ShellCompDirectiveDefault
		}
		if !has {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return offer(cmd, func(root string) ([]string, error) {
			v, err := model.Open(root).VSwitch(args[0])
			if err != nil {
				return nil, err
			}
			defer v.Close()
			names, err := v.Blocks(args[1])
			typed := cidrs(args[2:])
			return slices.DeleteFunc(names, func(name string) bool { return slices.Contains(typed, name) }), err
		})
	}
}

// cidrs writes each typed block as the commands read it, and leaves out what is none.
func cidrs(typed []string) []string {
	var blocks []string
	for _, text := range typed {
		if block, err := topology.ParseBlock(text); err == nil {
			blocks = append(blocks, block.CIDR())
		}
	}
	return blocks
}

// switchClusters completes a vSwitch of the kind, then those clusters that fit it, none twice.
func switchClusters(vswitch Kind, fit func(root, vswitch string) ([]string, error)) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if afterDash(cmd) {
			return nil, cobra.ShellCompDirectiveDefault
		}
		if len(args) == 0 {
			return offer(cmd, vswitch)
		}
		return offer(cmd, func(root string) ([]string, error) {
			names, err := fit(root, args[0])
			if err != nil {
				return nil, err
			}
			return slices.DeleteFunc(names, func(name string) bool { return slices.Contains(args[1:], name) }), nil
		})
	}
}

// freeClusters lists the clusters on no vSwitch, when every vSwitch file is plain and can be read.
func freeClusters(root string) ([]string, error) {
	if err := plainSwitches(root); err != nil {
		return nil, err
	}
	p := model.Open(root)
	switches, err := p.VSwitches()
	if err != nil {
		return nil, err
	}
	free, err := p.Clusters()
	if err != nil {
		return nil, err
	}
	for _, name := range switches {
		on, err := clustersOn(root, name)
		if err != nil {
			return nil, err
		}
		free = slices.DeleteFunc(free, func(c string) bool { return slices.Contains(on, c) })
	}
	return free, nil
}

// clustersOn lists the clusters the vSwitch's file lists, sorted.
func clustersOn(root, vswitch string) ([]string, error) {
	v, err := model.Open(root).VSwitch(vswitch)
	if err != nil {
		return nil, err
	}
	defer v.Close()
	return v.Clusters()
}

func checkHasClusters(_, name string, v *model.VSwitch) error {
	clusters, err := v.Clusters()
	if err == nil && len(clusters) == 0 {
		err = fmt.Errorf("%s lists no cluster", name)
	}
	return err
}

// readable fails unless every part of the vSwitch's file is valid.
func readable(v *model.VSwitch) error {
	_, idErr := v.ID()
	_, vlanErr := v.VLAN()
	_, subnetsErr := v.Subnets()
	_, clustersErr := v.Clusters()
	return errors.Join(idErr, vlanErr, subnetsErr, clustersErr)
}

// plainSwitches fails unless every vSwitch file is plain.
func plainSwitches(root string) error {
	names, err := model.Open(root).VSwitches()
	if err != nil {
		return err
	}
	for _, name := range names {
		if err := plain(topology.VSwitchFile(root, name)); err != nil {
			return err
		}
	}
	return nil
}

// admins lists the admins of the project file.
func admins(root string) ([]string, error) {
	if err := plain(filepath.Join(root, project.File)); err != nil {
		return nil, err
	}
	settings, err := model.Open(root).Settings()
	if err != nil {
		return nil, err
	}
	return settings.Admins()
}

// dnsProviders lists the DNS providers of the project file.
func dnsProviders(root string) ([]string, error) {
	if err := plain(filepath.Join(root, project.File)); err != nil {
		return nil, err
	}
	settings, err := model.Open(root).Settings()
	if err != nil {
		return nil, err
	}
	return settings.DNSProviders(), nil
}

// issuers lists the certificate issuers a cluster of the project can run.
func issuers(root string) ([]string, error) {
	if err := plain(filepath.Join(root, project.File)); err != nil {
		return nil, err
	}
	settings, err := model.Open(root).Settings()
	if err != nil {
		return nil, err
	}
	declared, err := settings.Certificates()
	return append(declared.Names(), project.ReservedIssuer), err
}

// slackNames is the kind of the tenants and the names in the Slack file that fit, when the files that tell of them are plain.
func slackNames(fits func(s entail.Slack, name string) bool) Kind {
	return func(root string) ([]string, error) {
		if err := plain(filepath.Join(root, project.File)); err != nil {
			return nil, err
		}
		settings, err := model.Open(root).Settings()
		if err != nil {
			return nil, err
		}
		ingest, err := settings.Ingest()
		if err != nil {
			return nil, err
		}
		clusters, err := topology.Clusters(root)
		if err != nil {
			return nil, err
		}
		var files []string
		for _, c := range clusters {
			files = append(files, topology.ClusterFile(root, c))
		}
		slack := filepath.Join(root, entail.LGTMFolder(ingest.Cluster), entail.SlackFile)
		if _, err := os.Lstat(slack); err == nil {
			files = append(files, slack)
		}
		if err := plain(files...); err != nil {
			return nil, err
		}
		s, err := entail.ReadSlack(root, ingest)
		if err != nil {
			return nil, err
		}
		return slices.DeleteFunc(s.Names(), func(name string) bool { return !fits(s, name) }), nil
	}
}

func dnsZones(root string) ([]string, error) {
	if err := plain(filepath.Join(root, project.File)); err != nil {
		return nil, err
	}
	settings, err := model.Open(root).Settings()
	if err != nil {
		return nil, err
	}
	dns, err := settings.DNS()
	return slices.Sorted(maps.Keys(dns.Zones)), err
}

// switches is the kind of a vSwitch whose file is valid and that check does not refuse.
func switches(check func(root, name string, v *model.VSwitch) error) Kind {
	return func(root string) ([]string, error) {
		names, err := model.Open(root).VSwitches()
		if err != nil {
			return nil, err
		}
		return slices.DeleteFunc(names, func(name string) bool {
			v, err := model.Open(root).VSwitch(name)
			if err != nil {
				return true
			}
			defer v.Close()
			return check(root, name, v) != nil
		}), nil
	}
}

// plain fails unless every path is a regular file and no link: Tab reads no other, as reading one can block the shell.
func plain(paths ...string) error {
	for _, path := range paths {
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is no regular file", path)
		}
	}
	return nil
}

// readCluster reads the cluster's topology file when it is plain. A fault in it is not judged: Tab offers names of a file half written.
func readCluster(root, cluster string) (topology.Cluster, error) {
	if err := plain(topology.ClusterFile(root, cluster)); err != nil {
		return topology.Cluster{}, err
	}
	c, err := model.Open(root).Cluster(cluster)
	if err != nil {
		return topology.Cluster{}, err
	}
	return topology.ParseCluster(topology.ClusterFile("", cluster), c.Topology())
}

// checkDeletable is hetzner.CheckDeletable, which reads every vSwitch file, when all of them are plain.
func checkDeletable(root, name string, v *model.VSwitch) error {
	if err := plainSwitches(root); err != nil {
		return err
	}
	return hetzner.CheckDeletable(name, v)
}

// errOwnText comes with names that are the CLI's own text, not the project's, which pass unfiltered.
var errOwnText = errors.New("the CLI's own text")

// components lists the components the CLI carries, the same for every project.
func components(string) ([]string, error) {
	var names []string
	for _, c := range component.List() {
		names = append(names, cobra.CompletionWithDesc(c.Name, c.Summary))
	}
	return names, errOwnText
}

// vmsOn lists the VMs that the cluster files of the project at root put on the host.
func vmsOn(root, host string) ([]string, error) {
	clusters, err := model.Open(root).Clusters()
	if err != nil {
		return nil, err
	}
	var vms []string
	for _, name := range clusters {
		c, err := readCluster(root, name)
		var refused *topology.NameError
		if errors.As(err, &refused) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, n := range c.Nodes {
			if n.Host == host {
				vms = append(vms, name+"/"+n.Name)
			}
		}
	}
	return vms, nil
}

// offer is the names of kind that offered matches, or all of the CLI's own text, or none when they can't be listed.
func offer(cmd *cobra.Command, kind Kind) ([]cobra.Completion, cobra.ShellCompDirective) {
	root, err := flags.ProjectRoot(cmd)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	names, err := kind(root)
	switch {
	case errors.Is(err, errOwnText):
	case err != nil:
		return nil, cobra.ShellCompDirectiveNoFileComp
	default:
		names = slices.DeleteFunc(names, func(name string) bool { return !offered.MatchString(name) })
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}
