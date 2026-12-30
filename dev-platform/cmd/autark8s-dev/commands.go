// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// commandLine is one run of the command: where it prints, and the status it ends with.
type commandLine struct {
	stdout, stderr io.Writer
	input          io.Reader
	status         int
}

// noun makes a noun's command: it declares that command's flags, and returns what sends its request.
type noun func(command string, flags *pflag.FlagSet) request

// tree is every command of autark8s-dev.
func (l *commandLine) tree() *cobra.Command {
	cobra.EnableCommandSorting = false
	root := l.group("autark8s-dev", "",
		"Operate the dev platform through its engine: namespaces with their networks and services, and servers as\nlocal VMs.")
	root.SetOut(l.stdout)
	root.SetErr(l.stderr)
	var showVersion bool
	root.Flags().BoolVar(&showVersion, "version", false, "print the version of autark8s-dev")
	group := root.RunE
	root.RunE = func(cmd *cobra.Command, args []string) error {
		if showVersion && len(args) == 0 {
			_, err := fmt.Fprintf(l.stdout, "autark8s-dev %s\n", versionText())
			return err
		}
		return group(cmd, args)
	}
	root.AddCommand(
		l.textLeaf(statusCommand, "status --namespace <name>", "show a namespace and what runs in it",
			"Show the network, servers and services of a namespace, with login commands, endpoints and help for failures."),
		l.namespaces(), l.servers(), l.vswitches(), l.services(), l.zones(), l.records(),
		l.repositories(), l.gitKeys(), l.buckets(), l.users(), l.rootCA(),
	)
	l.addHelp(root)
	l.addCompletion(root)
	return root
}

// versionText is the version, saying so of a build that no package was made from.
func versionText() string {
	if version == "devel" {
		return "devel (not a release)"
	}
	return version
}

// group is a command that only holds others: alone, or with an unknown one, it is used wrongly.
func (l *commandLine) group(name, short, long string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   name,
		Short: short,
		Long:  long,
		Args:  cobra.ArbitraryArgs,
		// An unknown command is named, whatever flags follow it.
		FParseErrWhitelist: cobra.FParseErrWhitelist{UnknownFlags: true},
		SilenceUsage:       true,
		SilenceErrors:      true,
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) > 0 {
			return unknownCommand(cmd, args[0])
		}
		cmd.SetOut(l.stderr)
		defer cmd.SetOut(nil)
		l.status = 2
		return cmd.Help()
	}
	return cmd
}

// unknownCommand names a command that does not exist, and the ones that look like it.
func unknownCommand(parent *cobra.Command, name string) error {
	under := strings.TrimPrefix(parent.CommandPath()+" ", "autark8s-dev ")
	message := fmt.Sprintf("there is no command %q.", under+name)
	// A short word is two edits from commands that have nothing to do with it, rm from ls.
	parent.SuggestionsMinimumDistance = 2
	if len(name) <= 3 {
		parent.SuggestionsMinimumDistance = 1
	}
	suggestions := parent.SuggestionsFor(name)
	if len(suggestions) > 0 {
		for i := range suggestions {
			suggestions[i] = fmt.Sprintf("%q", under+suggestions[i])
		}
		message += " Did you mean " + strings.Join(suggestions, " or ") + "?"
	}
	return wrongUse("%s", message)
}

// leaf is one command of a noun, with its flags; use starts with its name, and lists its arguments and flags.
func (l *commandLine) leaf(of noun, use, short, long string) *cobra.Command {
	cmd := l.textLeaf(of, use, short, long)
	cmd.Flags().Bool("json", false, "print JSON for scripts")
	return cmd
}

func (l *commandLine) destructive(of noun, use, short, long string) *cobra.Command {
	cmd := l.leaf(of, use+" [--yes] [--json]", short, long)
	cmd.Flags().Bool("yes", false, "remove without asking (use in scripts started from a terminal)")
	return cmd
}

// textLeaf builds a command with text output and its own flags.
func (l *commandLine) textLeaf(of noun, use, short, long string) *cobra.Command {
	cmd := &cobra.Command{
		Use:                   use,
		Short:                 short,
		Long:                  long,
		DisableFlagsInUseLine: true,
		SilenceUsage:          true,
		SilenceErrors:         true,
	}
	name, _, _ := strings.Cut(use, " ")
	cmd.Flags().SortFlags = false
	send := of(name, cmd.Flags())
	if ns := cmd.Flags().Lookup("namespace"); ns != nil && name != "rm" {
		cmd.Use = strings.Replace(cmd.Use, " --namespace <name>", " [--namespace <name>]", 1)
		ns.Usage += " (default: AUTARK8S_DEV_NAMESPACE, then the only namespace)"
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		// A help flag never sends a request, also one given as false, which Cobra runs the command for.
		if cmd.Flags().Changed("help") {
			return cmd.Help()
		}
		l.status = l.carryOut(cmd, send, args)
		return nil
	}
	return cmd
}

// addHelp replaces Cobra's help command and help flag, which answer an unknown command with status 0.
func (l *commandLine) addHelp(root *cobra.Command) {
	root.SetHelpCommand(&cobra.Command{
		Use:           "help [command]",
		Short:         "Help about any command",
		SilenceUsage:  true,
		SilenceErrors: true,
		ValidArgsFunction: func(cmd *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			return commandNames(cmd.Root(), args), cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			found, rest, err := cmd.Root().Find(args)
			if err != nil {
				return err
			}
			if len(rest) > 0 {
				return unknownCommand(found, rest[0])
			}
			found.InitDefaultHelpFlag()
			return found.Help()
		},
	})
	help := root.HelpFunc()
	root.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		words := cmd.Flags().Args()
		if cmd.HasSubCommands() && len(words) > 0 && cmd.Flags().Changed("help") {
			fmt.Fprintf(l.stderr, "autark8s-dev: %v\n", unknownCommand(cmd, words[0]))
			l.status = 2
			return
		}
		help(cmd, args)
	})
}

// commandNames is the commands under the one that words name.
func commandNames(root *cobra.Command, words []string) []string {
	found, rest, err := root.Find(words)
	if err != nil || len(rest) > 0 {
		return nil
	}
	var names []string
	for _, c := range found.Commands() {
		if c.IsAvailableCommand() {
			names = append(names, cobra.CompletionWithDesc(c.Name(), c.Short))
		}
	}
	return names
}

// flagBeforeCommand is a flag that stands where a command's name is due, or "" when there is none.
func flagBeforeCommand(root *cobra.Command, args []string) string {
	cmd := root
	isName := func(arg string) bool { return !strings.HasPrefix(arg, "-") }
	for n, arg := range args {
		if !cmd.HasSubCommands() {
			break
		}
		if len(arg) > 1 && strings.HasPrefix(arg, "-") {
			alone := !slices.ContainsFunc(args[n+1:], isName)
			if alone && slices.Contains([]string{"-h", "--help", "--version"}, arg) {
				continue
			}
			return arg
		}
		i := slices.IndexFunc(cmd.Commands(), func(c *cobra.Command) bool { return c.Name() == arg })
		if i < 0 {
			break
		}
		cmd = cmd.Commands()[i]
	}
	return ""
}

// longFlags writes a long flag given with one dash, as scripts may, with two.
func longFlags(root *cobra.Command, args []string) []string {
	takesValue := map[string]bool{}
	var collect func(*cobra.Command)
	collect = func(cmd *cobra.Command) {
		cmd.Flags().VisitAll(func(f *pflag.Flag) {
			takesValue[f.Name] = f.NoOptDefVal == ""
			if f.Shorthand != "" {
				takesValue[f.Shorthand] = takesValue[f.Name]
			}
		})
		for _, c := range cmd.Commands() {
			collect(c)
		}
	}
	collect(root)
	out := slices.Clone(args)
	for i := 0; i < len(out) && out[i] != "--"; i++ {
		name, ok := strings.CutPrefix(out[i], "-")
		if !ok || name == "" {
			continue
		}
		name, two := strings.CutPrefix(name, "-")
		name, _, inline := strings.Cut(name, "=")
		if !two && len(name) > 1 {
			out[i] = "-" + out[i]
		}
		if takesValue[name] && !inline {
			i++
		}
	}
	return out
}

func (l *commandLine) namespaces() *cobra.Command {
	group := l.group("namespace", "Make and remove namespaces and their networks",
		"Make and remove namespaces, each with a network of its own.")
	of := namespaceCommands(l.stderr)
	group.AddCommand(
		l.leaf(of, "create <name> [--gateway <address/prefix> ...] [--json]",
			"record a namespace and make its network", "Record a namespace and make its network. Without --gateway the engine chooses a free documentation /28."),
		l.leaf(of, "ls [--json]", "list every namespace",
			"List every namespace, and whether its network is on the workstation."),
		l.leaf(of, "up <name> [--json]", "make a namespace's network again",
			"Make a namespace's network again, as after a restart of the workstation."),
		l.destructive(of, "rm <name>", "remove a namespace",
			"Remove a namespace's servers, vSwitches and network, then the namespace."),
	)
	return group
}

func (l *commandLine) servers() *cobra.Command {
	group := l.group("server", "Order and run virtual servers", "Order and run virtual servers.")
	group.AddCommand(
		l.leaf(l.serverCommand, "offers [<name>] [--json]", "list sample servers",
			"Choose a server for host setup, a disk mirror or the quickstart. See which drives this workstation's QEMU supports.\n"+
				"Use server offers <name> --json to start a description file."),
		l.leaf(l.serverCommand, "create --namespace <name> [--name <name>] [--offer <name> | --description <file>] --image <path-or-https-url> "+
			"[--image-checksum <hex>] [--address <address>] [--ssh-key <public key file> ...] [--resolver <address>] [--no-wait] [--json]",
			"order a server and start it",
			"Create a server with the hardware a description orders, and start it from a base OS image on its first drive.\n"+
				"Without a name or address the server is called server. Give --name to make another.\n"+
				"The description is JSON:\n\n"+
				`  {"cpu": "Intel Core i7-6700", "memory_gib": 16, "drives": [{"type": "nvme", "capacity_gib": 512}]}`),
		l.leaf(l.serverCommand, "ls [--namespace <name>] [--json]", "list servers", "List every server, or one namespace's."),
		l.leaf(l.serverCommand, "show <name-or-id> [--namespace <name>] [--json]", "show one server", "Show one server in full."),
		l.textLeaf(l.serverLogs, "logs <name-or-id> [--namespace <name>] [-f]", "read a server's log",
			"Show the last 100 lines of a server's serial console, even after it stops.\n"+
				"If the VM failed, show its journal first. Output may contain secrets."),
		l.serverSSH(),
		l.leaf(l.serverCommand, "stop <name-or-id> [--namespace <name>] [--json]", "shut a server down",
			fmt.Sprintf("Shut a server down, cutting its power if its guest has not shut down within %d seconds.", protocol.StopLimit/time.Second)),
		l.leaf(l.serverCommand, "start <name-or-id> [--namespace <name>] [--json]", "start a server again", "Start a server again from its drives."),
		l.leaf(l.serverCommand, "reset <name-or-id> [--namespace <name>] [--json]", "reset a running server",
			"Reset a running server without asking its guest, as a provider's hardware reset does."),
		l.destructive(l.serverCommand, "rm <name-or-id> [--namespace <name>]", "remove a server",
			"Cut power immediately and remove the server with its drives and uplink, detached from every vSwitch."),
	)
	addNameFlags(group)
	return group
}

func (l *commandLine) vswitches() *cobra.Command {
	group := l.group("vswitch", "Make vSwitches and attach servers to them", "Make vSwitches and attach servers to them.")
	group.AddCommand(
		l.leaf(vswitchCommand, "create --namespace <name> [--name <name>] --vlan <ID> --gateway <address/prefix> [--gateway ...] [--json]",
			"make a vSwitch on a VLAN ID",
			"Create a vSwitch on a VLAN ID, "+vlanRange+", with the workstation's gateway on each of its subnets."),
		l.leaf(vswitchCommand, "ls [--namespace <name>] [--json]", "list vSwitches", "List every vSwitch, or one namespace's."),
		l.leaf(vswitchCommand, "show <name-or-id> [--namespace <name>] [--json]", "show one vSwitch",
			"Show one vSwitch in full, with the servers attached to it."),
		l.leaf(vswitchCommand, "attach <name-or-id> <server-name-or-id> [--namespace <name>] [--json]", "attach a server",
			"Attach a server of the vSwitch's namespace: its uplink carries the VLAN, which the server tags itself."),
		l.leaf(vswitchCommand, "detach <name-or-id> <server-name-or-id> [--namespace <name>] [--json]", "detach a server", "Detach a server from the vSwitch."),
		l.leaf(vswitchCommand, "rm <name-or-id> [--namespace <name>] [--json]", "remove a vSwitch", "Detach the vSwitch's servers and remove it."),
	)
	addNameFlags(group)
	return group
}

func (l *commandLine) services() *cobra.Command {
	const kinds = "dns|git|acme|s3|registry|oidc"
	group := l.group("service", "Run a namespace's services",
		"Run a namespace's services. Its DNS service is made, started again and removed with it; its Git, ACME, S3\n"+
			"and OIDC services and its registry start on demand.")
	group.AddCommand(
		l.leaf(l.serviceCommand, "ls [--namespace <name>] [--json]", "list services",
			"List every namespace's services, or one namespace's, without their keys."),
		l.leaf(l.serviceCommand, "show "+kinds+" --namespace <name> [--json]", "show a service, with its keys",
			"Show a namespace's service in full: for DNS its address, zones and TSIG key, secret included; for Git its\n"+
				"address and its known_hosts line; for ACME the URL of its directory and the root its certificates chain to;\n"+
				"for S3 its endpoint and the namespace's key pair, secret included; for the registry its endpoint, and the user\n"+
				"and password a push or a delete needs; for OIDC its issuer's URL and the root."),
		l.textLeaf(l.serviceCommand, "env s3 --namespace <name>", "set up a shell for S3",
			"Print shell exports for the S3 endpoint, region, key pair and workstation CA bundle. Output includes the secret key.\n"+
				"This clears the session token and S3 endpoint override. You lose your AWS profile until you close this shell.\n\n"+
				"In a terminal:\n  settings=$(autark8s-dev service env s3 --namespace dev) && eval \"$settings\"\n\n"+
				"In a POSIX shell script:\n  settings=$(autark8s-dev service env s3 --namespace dev) || exit 1\n  eval \"$settings\""),
		l.textLeaf(l.serviceLogs, "logs "+kinds+" --namespace <name> [-f]", "read a service's log",
			"Show the last 100 journal entries of a service, even after it stops or fails. Output may contain secrets."),
		l.leaf(l.serviceCommand, "stop "+kinds+" --namespace <name> [--json]", "stop a service",
			"Stop a namespace's service; the ACME service stops with the DNS service."),
		l.leaf(l.serviceCommand, "start "+kinds+" --namespace <name> [--json]", "start a service",
			"Start a namespace's service, making its network first when it is missing. The first start of any but\n"+
				"dns makes it; s3, registry and oidc start the ACME service too, and make it when the namespace has none."),
		l.destructive(l.serviceCommand, "rm git|acme|s3|registry|oidc --namespace <name>", "remove a service and what it holds",
			"Remove a namespace's Git service with its repositories and keys, its ACME service with its CA and accounts,\n"+
				"its S3 service with its buckets and key pair, its registry with what it holds, or its\n"+
				"OIDC service with its users and signing key."),
	)
	return group
}

func (l *commandLine) zones() *cobra.Command {
	group := l.group("zone", "Manage a namespace's DNS zones", "Manage the zones of a namespace's DNS service.")
	group.AddCommand(
		l.leaf(zoneCommand, "add <name> --namespace <name> [--json]", "add a zone",
			"Add a zone under the namespace's suffix, which namespace ls shows and which is a zone from the start:\n"+
				"relative to it, such as lab, or in full."),
		l.leaf(zoneCommand, "ls --namespace <name> [--json]", "list zones", "List a namespace's zones, its suffix first."),
		l.destructive(zoneCommand, "rm <name> --namespace <name>", "remove a zone", "Remove a zone and every record in it."),
	)
	return group
}

func (l *commandLine) records() *cobra.Command {
	group := l.group("record", "Manage a namespace's DNS records", "Manage IPv4 addresses in a namespace's DNS zones.")
	group.AddCommand(
		l.leaf(l.recordCommand, "add <name> <address> --namespace <name> [--json]", "add an IPv4 address",
			"Add an IPv4 address to a name relative to the namespace's suffix, such as k8s.demo, or in full.\n"+
				"Find the suffix with namespace ls. To change a name's address, remove the name first."),
		l.leaf(l.recordCommand, "ls --namespace <name> [--json]", "list IPv4 addresses",
			"List IPv4 addresses in all the namespace's zones, leaving out service and name server addresses."),
		l.leaf(l.recordCommand, "rm <name> --namespace <name> [--json]", "remove a name's IPv4 addresses",
			"Remove all IPv4 addresses of a name relative to the namespace's suffix or in full, including those added by external-dns."),
	)
	return group
}

func (l *commandLine) repositories() *cobra.Command {
	group := l.group("repo", "Manage a namespace's Git repositories", "Manage the repositories of a namespace's Git service.")
	group.AddCommand(
		l.leaf(repoCommand, "add <name> --namespace <name> [--json]", "add a repository",
			fmt.Sprintf("Add a repository, pushed to and cloned from at ssh://git@<gateway>:%d/<name>.git.", gitPort)),
		l.leaf(repoCommand, "ls --namespace <name> [--json]", "list repositories", "List a namespace's repositories."),
		l.destructive(repoCommand, "rm <name> --namespace <name>", "remove a repository", "Remove a repository and its history."),
	)
	return group
}

func (l *commandLine) gitKeys() *cobra.Command {
	group := l.group("git-key", "Manage the keys of a namespace's Git service",
		"Manage the keys of a namespace's Git service, each for every repository of the namespace.")
	group.AddCommand(
		l.leaf(gitKeyCommand, "add <name> --namespace <name> --key <public key file> --access read|write [--json]",
			"register a public key", "Register a public key: read clones, write also pushes."),
		l.leaf(gitKeyCommand, "ls --namespace <name> [--json]", "list keys", "List a namespace's Git keys."),
		l.leaf(gitKeyCommand, "rm <name> --namespace <name> [--json]", "remove a key", "Remove a Git key."),
	)
	return group
}

func (l *commandLine) buckets() *cobra.Command {
	group := l.group("bucket", "Manage a namespace's S3 buckets",
		"Manage the buckets of a namespace's S3 service, which must run.")
	group.AddCommand(
		l.leaf(bucketCommand, "add <name> --namespace <name> [--object-lock] [--json]", "make a bucket",
			"Make a bucket; --object-lock turns its versioning on too, and is chosen only here."),
		l.leaf(bucketCommand, "set <name> --namespace <name> --versioning on|suspended [--json]", "change a bucket's versioning",
			"Turn a bucket's versioning on, or suspend it; a bucket with object lock keeps it on."),
		l.leaf(bucketCommand, "ls --namespace <name> [--json]", "list buckets",
			"List a namespace's buckets, with their versioning and object lock."),
		l.leaf(bucketCommand, "rm <name> --namespace <name> [--json]", "remove an empty bucket", "Remove an empty bucket."),
	)
	return group
}

func (l *commandLine) users() *cobra.Command {
	group := l.group("user", "Manage the users of a namespace's OIDC service",
		"Manage the users a namespace's OIDC service signs in, by name alone: it asks for no password.")
	group.AddCommand(
		l.leaf(userCommand, "add <name> --namespace <name> [--role <role> ...] [--email <address>] [--json]", "add a user",
			"Add a user; a running service starts again, and everyone signs in again."),
		l.leaf(userCommand, "ls --namespace <name> [--json]", "list users", "List a namespace's users, with their roles and email."),
		l.leaf(userCommand, "rm <name> --namespace <name> [--json]", "remove a user",
			"Remove a user; a token they hold lasts until it ends: an hour after it was made, or whenever the\n"+
				"sign-in page was told; only service rm oidc, which drops the signing key, ends every token."),
	)
	return group
}

func (l *commandLine) rootCA() *cobra.Command {
	group := l.group("ca", "Show and remove your CA",
		"The CA, one for all your namespaces, whose root the workstation trusts for names under your namespaces' suffixes.")
	of := func(command string, _ *pflag.FlagSet) request { return caCommand(command) }
	group.AddCommand(
		l.leaf(of, "show [--json]", "print the CA's root",
			"Print the root, making the CA and having the workstation trust its root when there is none."),
		l.leaf(of, "rm [--json]", "remove the CA",
			"Remove the CA from the engine and its root from the workstation's trust store, once no namespace exists."),
	)
	return group
}
