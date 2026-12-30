// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// completionLimit is how long Tab waits for the engine's names.
const completionLimit = 2 * time.Second

// offered matches what may be put on the command line or shown beside it; a shell may evaluate anything else.
var offered = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._@-]*$`)

// choice is a value Tab may offer, with what says which it is, both as the engine names them.
type choice struct {
	value  string
	beside []string
}

// lister asks the engine for what one argument may be, given the namespace and the arguments typed before it. It only reads.
type lister func(ctx context.Context, client *protocol.EngineClient, namespace string, args []string) ([]choice, error)

// argumentNames says what each command's arguments are, in order.
var argumentNames = map[string][]lister{
	"namespace up":   {namespaceNames},
	"namespace rm":   {namespaceNames},
	"server offers":  {offerChoices},
	"server show":    {serverIDs},
	"server logs":    {serverIDs},
	"server ssh":     {serverIDs},
	"server stop":    {serverIDs},
	"server start":   {serverIDs},
	"server reset":   {resettableServerIDs},
	"server rm":      {serverIDs},
	"vswitch show":   {vswitchIDs},
	"vswitch rm":     {vswitchIDs},
	"vswitch attach": {vswitchIDs, unattachedServerIDs},
	"vswitch detach": {vswitchIDs, attachedServerIDs},
	"service show":   {serviceKinds},
	"service env":    {envServiceKinds},
	"service logs":   {serviceKinds},
	"service start":  {serviceKinds},
	"service stop":   {serviceKinds},
	"service rm":     {removableServiceKinds},
	"zone rm":        {zoneNames},
	"record rm":      {recordNames},
	"repo rm":        {repositoryNames},
	"git-key rm":     {gitKeyNames},
	"bucket set":     {bucketNames},
	"bucket rm":      {bucketNames},
	"user rm":        {userNames},
}

// addCompletion adds the completion command, and says what every argument and flag value may be.
func (l *commandLine) addCompletion(root *cobra.Command) {
	root.InitDefaultCompletionCmd()
	for _, cmd := range root.Commands() {
		switch cmd.Name() {
		case "help":
		case "status":
			completeCommand(cmd, nil)
		case "completion":
			group := l.group("completion", cmd.Short, cmd.Long)
			cmd.Args, cmd.RunE, cmd.FParseErrWhitelist = group.Args, group.RunE, group.FParseErrWhitelist
			cmd.SilenceUsage, cmd.SilenceErrors = true, true
		default:
			for _, leaf := range cmd.Commands() {
				completeCommand(leaf, argumentNames[cmd.Name()+" "+leaf.Name()])
			}
		}
	}
}

// completeCommand sets what Tab offers for a command's arguments and for the values of its flags.
func completeCommand(cmd *cobra.Command, arguments []lister) {
	cmd.ValidArgsFunction = func(cmd *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
		if len(args) >= len(arguments) {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return offer(cmd.Context(), args, arguments[len(args)], cmd)
	}
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		var values cobra.CompletionFunc
		switch f.Name {
		case "namespace":
			values = func(cmd *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
				return offer(cmd.Context(), args, namespaceNames, nil)
			}
		case "offer":
			values = cobra.FixedCompletions(offerNames, cobra.ShellCompDirectiveNoFileComp)
		case "access":
			values = cobra.FixedCompletions([]string{string(protocol.GitRead), string(protocol.GitWrite)}, cobra.ShellCompDirectiveNoFileComp)
		case "versioning":
			values = cobra.FixedCompletions([]string{string(protocol.VersioningOn), string(protocol.VersioningSuspended)}, cobra.ShellCompDirectiveNoFileComp)
		case "description", "image", "key", "ssh-key":
			// A file, which the shell completes.
			return
		default:
			if f.NoOptDefVal != "" {
				return
			}
			values = cobra.NoFileCompletions
		}
		_ = cmd.RegisterFlagCompletionFunc(f.Name, values)
	})
}

// offer is what the engine names, or nothing, without a word, when it does not answer in time.
func offer(ctx context.Context, args []string, list lister, scoped *cobra.Command) ([]string, cobra.ShellCompDirective) {
	// Without a socket the engine's lists fail, and the fixed ones still answer.
	socket, _ := protocol.EngineSocket()
	ctx, cancel := context.WithTimeout(ctx, completionLimit)
	defer cancel()
	client := protocol.NewEngineClient(socket)
	var namespace string
	if scoped != nil {
		if scoped.Parent().Name() == "bucket" && scoped.Name() == "set" {
			if err := chooseNamespace(ctx, scoped, client); err != nil {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
		}
		namespace, _ = scoped.Flags().GetString("namespace")
		if scoped.Parent().Name() == "server" || scoped.Parent().Name() == "vswitch" {
			namespace = nameScope(scoped, args)
			if namespace == "" && scoped.Flags().Changed("namespace") {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
		}
	}
	choices, err := list(ctx, client, namespace, args)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	if scoped != nil && scoped.Name() == "rm" && namespace == "" {
		kind := scoped.Parent().Name()
		if kind == "server" || kind == "vswitch" {
			choices = slices.DeleteFunc(choices, func(c choice) bool { return !validID(kind, c.value) })
		}
	}
	return plain(choices), cobra.ShellCompDirectiveNoFileComp
}

// plain writes the choices for the shell, leaving out each value or part of one that a shell might evaluate.
func plain(choices []choice) []string {
	var lines []string
	for _, c := range choices {
		if !offered.MatchString(c.value) {
			continue
		}
		parts := slices.DeleteFunc(c.beside, func(part string) bool { return !offered.MatchString(part) })
		if len(parts) == 0 {
			lines = append(lines, c.value)
			continue
		}
		// bash and fish put the parentheses round it themselves.
		lines = append(lines, cobra.CompletionWithDesc(c.value, strings.Join(parts, ", ")))
	}
	return lines
}

func namespaceNames(ctx context.Context, client *protocol.EngineClient, _ string, _ []string) ([]choice, error) {
	namespaces, err := client.Namespaces(ctx)
	var names []choice
	for _, ns := range namespaces {
		names = append(names, choice{value: ns.Name})
	}
	return names, err
}

func serverIDs(ctx context.Context, client *protocol.EngineClient, ns string, _ []string) ([]choice, error) {
	return servers(ctx, client, ns, func(protocol.Server) bool { return true })
}

// resettableServerIDs is the servers the engine resets: those whose VM runs or is starting.
func resettableServerIDs(ctx context.Context, client *protocol.EngineClient, ns string, _ []string) ([]choice, error) {
	return servers(ctx, client, ns, func(s protocol.Server) bool {
		return serverStatus(s) == string(protocol.VMRunning) || serverStatus(s) == string(protocol.VMStarting)
	})
}

// servers is the namespace's servers, or every server, that keep accepts.
func servers(ctx context.Context, client *protocol.EngineClient, namespace string, keep func(protocol.Server) bool) ([]choice, error) {
	all, err := client.Servers(ctx, namespace)
	counts := make(map[string]int)
	for _, s := range all {
		counts[s.Name]++
	}
	var ids []choice
	for _, s := range all {
		if keep(s) {
			ids = append(ids, resourceChoices("server", counts, s.ID, s.Name, s.Namespace, serverStatus(s))...)
		}
	}
	return ids, err
}

func resourceChoices(kind string, counts map[string]int, id, name, ns, state string) []choice {
	choices := []choice{{id, []string{name, ns, state}}}
	if name != "" && counts[name] == 1 && !validID(kind, name) {
		choices = append(choices, choice{name, []string{id, ns, state}})
	}
	return choices
}

func vswitchIDs(ctx context.Context, client *protocol.EngineClient, ns string, _ []string) ([]choice, error) {
	switches, err := client.VSwitches(ctx, ns)
	counts := make(map[string]int)
	for _, v := range switches {
		counts[v.Name]++
	}
	var ids []choice
	for _, v := range switches {
		ids = append(ids, resourceChoices("vswitch", counts, v.ID, v.Name, v.Namespace, fmt.Sprintf("VLAN-%d", v.VLAN))...)
	}
	return ids, err
}

// unattachedServerIDs is the servers of the vSwitch's namespace that are not on it.
func unattachedServerIDs(ctx context.Context, client *protocol.EngineClient, ns string, args []string) ([]choice, error) {
	return serversOf(ctx, client, ns, args[0], false)
}

func attachedServerIDs(ctx context.Context, client *protocol.EngineClient, ns string, args []string) ([]choice, error) {
	return serversOf(ctx, client, ns, args[0], true)
}

func serversOf(ctx context.Context, client *protocol.EngineClient, ns, vswitch string, attached bool) ([]choice, error) {
	if !validID("vswitch", vswitch) {
		item, err := lookup(ctx, client, "vswitch", vswitch, ns)
		if err != nil {
			return nil, err
		}
		vswitch = item.id
	}
	v, err := client.VSwitch(ctx, vswitch)
	if err != nil {
		return nil, err
	}
	if ns != "" && ns != v.Namespace {
		return nil, nil
	}
	return servers(ctx, client, v.Namespace, func(s protocol.Server) bool { return slices.Contains(v.Servers, s.ID) == attached })
}

func envServiceKinds(context.Context, *protocol.EngineClient, string, []string) ([]choice, error) {
	return []choice{{value: string(protocol.ServiceS3)}}, nil
}

func serviceKinds(context.Context, *protocol.EngineClient, string, []string) ([]choice, error) {
	var kinds []choice
	for _, kind := range protocol.ServiceKinds {
		kinds = append(kinds, choice{value: string(kind)})
	}
	return kinds, nil
}

// removableServiceKinds leaves out DNS, which goes with its namespace.
func removableServiceKinds(ctx context.Context, client *protocol.EngineClient, namespace string, args []string) ([]choice, error) {
	kinds, err := serviceKinds(ctx, client, namespace, args)
	return slices.DeleteFunc(kinds, func(kind choice) bool { return kind.value == string(protocol.ServiceDNS) }), err
}

// inNamespace lists what a namespace holds by name; with no namespace given there is none to ask about.
func inNamespace[T any](list func(*protocol.EngineClient, context.Context, string) ([]T, error), name func(T) string) lister {
	return func(ctx context.Context, client *protocol.EngineClient, namespace string, _ []string) ([]choice, error) {
		if namespace == "" {
			return nil, nil
		}
		held, err := list(client, ctx, namespace)
		var names []choice
		for _, one := range held {
			names = append(names, choice{value: name(one)})
		}
		return names, err
	}
}

var (
	repositoryNames = inNamespace((*protocol.EngineClient).Repositories, func(r protocol.Repository) string { return r.Name })
	gitKeyNames     = inNamespace((*protocol.EngineClient).GitKeys, func(k protocol.GitKey) string { return k.Name })
	bucketNames     = inNamespace((*protocol.EngineClient).Buckets, func(b protocol.Bucket) string { return b.Name })
	userNames       = inNamespace((*protocol.EngineClient).Users, func(u protocol.User) string { return u.Name })
	allZoneNames    = inNamespace((*protocol.EngineClient).Zones, func(zone string) string { return zone })
	allRecordNames  = inNamespace((*protocol.EngineClient).Records, func(r protocol.Record) string { return r.Name })
)

// recordNames is each name record ls lists, once however many addresses it has.
func recordNames(ctx context.Context, client *protocol.EngineClient, namespace string, args []string) ([]choice, error) {
	names, err := allRecordNames(ctx, client, namespace, args)
	// The engine lists a name's addresses together.
	return slices.CompactFunc(names, func(a, b choice) bool { return a.value == b.value }), err
}

// zoneNames is the zones that can be removed: all but the first, the namespace's suffix.
func zoneNames(ctx context.Context, client *protocol.EngineClient, namespace string, args []string) ([]choice, error) {
	zones, err := allZoneNames(ctx, client, namespace, args)
	if len(zones) == 0 {
		return nil, err
	}
	return zones[1:], err
}
