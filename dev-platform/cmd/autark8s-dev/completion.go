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

// lister asks the engine for what one argument may be, given the namespace and the arguments typed before it. It only reads.
type lister func(ctx context.Context, client *protocol.EngineClient, namespace string, args []string) ([]string, error)

// argumentNames says what each command's arguments are, in order.
var argumentNames = map[string][]lister{
	"namespace up":   {namespaceNames},
	"namespace rm":   {namespaceNames},
	"server show":    {serverIDs},
	"server stop":    {serverIDs},
	"server start":   {serverIDs},
	"server reset":   {serverIDs},
	"server rm":      {serverIDs},
	"vswitch show":   {vswitchIDs},
	"vswitch rm":     {vswitchIDs},
	"vswitch attach": {vswitchIDs, unattachedServerIDs},
	"vswitch detach": {vswitchIDs, attachedServerIDs},
	"service show":   {serviceKinds},
	"service start":  {serviceKinds},
	"service stop":   {serviceKinds},
	"service rm":     {removableServiceKinds},
	"zone rm":        {zoneNames},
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
		return offer(cmd, args, arguments[len(args)])
	}
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		var values cobra.CompletionFunc
		switch f.Name {
		case "namespace":
			values = func(cmd *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
				return offer(cmd, args, namespaceNames)
			}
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
func offer(cmd *cobra.Command, args []string, list lister) ([]string, cobra.ShellCompDirective) {
	socket, err := protocol.EngineSocket()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), completionLimit)
	defer cancel()
	var namespace string
	if flag := cmd.Flags().Lookup("namespace"); flag != nil {
		namespace = flag.Value.String()
	}
	names, err := list(ctx, protocol.NewEngineClient(socket), namespace, args)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	names = slices.DeleteFunc(names, func(name string) bool {
		value, _, _ := strings.Cut(name, "\t")
		return !offered.MatchString(value)
	})
	return names, cobra.ShellCompDirectiveNoFileComp
}

// beside is a value with what says which it is; a part a shell might evaluate is left out.
func beside(value string, parts ...string) string {
	parts = slices.DeleteFunc(parts, func(part string) bool { return !offered.MatchString(part) })
	// bash and fish put the parentheses round it themselves.
	return cobra.CompletionWithDesc(value, strings.Join(parts, ", "))
}

func namespaceNames(ctx context.Context, client *protocol.EngineClient, _ string, _ []string) ([]string, error) {
	namespaces, err := client.Namespaces(ctx)
	var names []string
	for _, ns := range namespaces {
		names = append(names, ns.Name)
	}
	return names, err
}

func serverIDs(ctx context.Context, client *protocol.EngineClient, namespace string, _ []string) ([]string, error) {
	servers, err := client.Servers(ctx, namespace)
	var ids []string
	for _, s := range servers {
		ids = append(ids, offeredServer(s))
	}
	return ids, err
}

func offeredServer(s protocol.Server) string {
	return beside(s.ID, s.Name, s.Namespace, serverStatus(s))
}

func vswitchIDs(ctx context.Context, client *protocol.EngineClient, namespace string, _ []string) ([]string, error) {
	switches, err := client.VSwitches(ctx, namespace)
	var ids []string
	for _, v := range switches {
		ids = append(ids, beside(v.ID, v.Name, v.Namespace, fmt.Sprintf("VLAN-%d", v.VLAN)))
	}
	return ids, err
}

// unattachedServerIDs is the servers of the vSwitch's namespace that are not on it.
func unattachedServerIDs(ctx context.Context, client *protocol.EngineClient, _ string, args []string) ([]string, error) {
	return serversOf(ctx, client, args[0], false)
}

func attachedServerIDs(ctx context.Context, client *protocol.EngineClient, _ string, args []string) ([]string, error) {
	return serversOf(ctx, client, args[0], true)
}

func serversOf(ctx context.Context, client *protocol.EngineClient, vswitch string, attached bool) ([]string, error) {
	v, err := client.VSwitch(ctx, vswitch)
	if err != nil {
		return nil, err
	}
	servers, err := client.Servers(ctx, v.Namespace)
	var ids []string
	for _, s := range servers {
		if slices.Contains(v.Servers, s.ID) == attached {
			ids = append(ids, offeredServer(s))
		}
	}
	return ids, err
}

func serviceKinds(context.Context, *protocol.EngineClient, string, []string) ([]string, error) {
	var kinds []string
	for _, kind := range protocol.ServiceKinds {
		kinds = append(kinds, string(kind))
	}
	return kinds, nil
}

// removableServiceKinds leaves out DNS, which goes with its namespace.
func removableServiceKinds(ctx context.Context, client *protocol.EngineClient, namespace string, args []string) ([]string, error) {
	kinds, err := serviceKinds(ctx, client, namespace, args)
	return slices.DeleteFunc(kinds, func(kind string) bool { return kind == string(protocol.ServiceDNS) }), err
}

// inNamespace lists what a namespace holds by name; with no namespace given there is none to ask about.
func inNamespace[T any](list func(*protocol.EngineClient, context.Context, string) ([]T, error), name func(T) string) lister {
	return func(ctx context.Context, client *protocol.EngineClient, namespace string, _ []string) ([]string, error) {
		if namespace == "" {
			return nil, nil
		}
		held, err := list(client, ctx, namespace)
		var names []string
		for _, one := range held {
			names = append(names, name(one))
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
)

// zoneNames is the zones that can be removed: all but the first, the namespace's suffix.
func zoneNames(ctx context.Context, client *protocol.EngineClient, namespace string, args []string) ([]string, error) {
	zones, err := allZoneNames(ctx, client, namespace, args)
	if len(zones) == 0 {
		return nil, err
	}
	return zones[1:], err
}
