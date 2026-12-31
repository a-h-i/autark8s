// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command autark8s-dev operates the dev platform's engine through its socket.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// version is the package's version, set at build time with -ldflags "-X main.version=<version>".
var version = "devel"

// gitPort is the port of every Git service, in the help.
const gitPort = 2222

// vlanRange is the VLAN IDs a vSwitch may have, in words.
var vlanRange = fmt.Sprintf("%d to %d", protocol.MinVLAN, protocol.MaxVLAN)

func main() {
	ctx, stop := untilSignal(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	status := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(status)
}

// signalled is the cause of a context a signal ended.
type signalled struct{ signal syscall.Signal }

func (s signalled) Error() string { return s.signal.String() }

// untilSignal returns a context that one of the signals ends, with the signal as its cause.
func untilSignal(parent context.Context, signals ...os.Signal) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(parent)
	received := make(chan os.Signal, 1)
	signal.Notify(received, signals...)
	go func() {
		select {
		case s := <-received:
			cancel(signalled{signal: s.(syscall.Signal)})
		case <-ctx.Done():
		}
	}()
	return ctx, func() {
		signal.Stop(received)
		cancel(nil)
	}
}

// errUsage: the command got the wrong arguments; its exit status is 2.
var errUsage = errors.New("wrong arguments")

// run carries out one command and returns its exit status: 0 done, 1 failed, 2 used wrongly, 128 and the signal's
// number when a signal ended it.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	line := &commandLine{input: terminalInput(stderr), stdout: stdout, stderr: stderr}
	root := line.tree()
	args = longFlags(root, args)
	if flag := flagBeforeCommand(root, args); flag != "" {
		fmt.Fprintf(stderr, "autark8s-dev: %s stands before the command: name the command first\n", flag)
		return 2
	}
	root.SetArgs(args)
	cmd, err := root.ExecuteContextC(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "autark8s-dev: %v\nRun '%s --help' for how to use it.\n", err, cmd.CommandPath())
		return 2
	}
	return line.status
}

// carryOut sends one command's request, prints what comes of it and returns the exit status.
func (l *commandLine) carryOut(cmd *cobra.Command, send request, names []string) int {
	ctx, stdout, stderr := cmd.Context(), l.stdout, l.stderr
	asJSON, _ := cmd.Flags().GetBool("json")
	socket, err := protocol.EngineSocket()
	if err != nil && cmd.Name() != "offers" {
		return report(stderr, asJSON, &protocol.Error{Code: protocol.CodeUnavailable, Source: protocol.SourceEngine, Message: err.Error()})
	}
	var usageErr *usageError
	var exit exitStatus
	client := protocol.NewEngineClient(socket)
	err = resolveArguments(ctx, cmd, client, names)
	if cmd.Name() == "rm" {
		notice := func() { missingRemoval(stderr, cmd, names) }
		if missingResource(cmd, names, err) {
			notice()
			return 0
		}
		client = client.OnNothingRemoved(notice)
		send = l.confirmRemoval(cmd, send)
	}
	var answer reply
	if err == nil {
		answer, err = send(ctx, client, names)
	}
	if err == nil && answer != nil {
		err = answer(stdout, asJSON)
	}
	var stopped signalled
	switch {
	case err != nil && errors.As(context.Cause(ctx), &stopped):
		return 128 + int(stopped.signal)
	case errors.As(err, &exit):
		return int(exit)
	case errors.As(err, &usageErr):
		fmt.Fprintf(stderr, "autark8s-dev: %s\n", usageErr.message)
		return 2
	case errors.Is(err, errUsage):
		fmt.Fprintf(stderr, "autark8s-dev: wrong arguments for %s\nUsage: %s\nRun '%s --help' for how to use it.\n",
			strings.TrimPrefix(cmd.CommandPath(), "autark8s-dev "), cmd.UseLine(), cmd.CommandPath())
		return 2
	}
	if err != nil {
		return report(stderr, asJSON, explain(err, socket))
	}
	if !asJSON && cmd.Parent().Name() == "server" && (cmd.Name() == "create" || cmd.Name() == "start") {
		tellOfLogout(ctx, stderr)
	}
	return 0
}

// reply prints a command's answer, as JSON for scripts or for a person.
type reply func(w io.Writer, asJSON bool) error

// request sends a command's request to the engine, and returns what prints its answer.
type request func(ctx context.Context, client *protocol.EngineClient, names []string) (reply, error)

// usageError is a wrong use the command can name.
type usageError struct{ message string }

func (u *usageError) Error() string { return u.message }

func wrongUse(format string, args ...any) error {
	return &usageError{message: fmt.Sprintf(format, args...)}
}

// namespaceCommands is the namespace noun, which prints a namespace's warnings on stderr.
func namespaceCommands(stderr io.Writer) noun {
	return func(command string, flags *pflag.FlagSet) request {
		return namespaceCommand(stderr, command, flags)
	}
}

// namespaceCommand declares a namespace command's flags, and returns what sends its request.
func namespaceCommand(stderr io.Writer, command string, flags *pflag.FlagSet) request {
	var gateways gatewayList
	if command == "create" {
		flags.Var(&gateways, "gateway", "a gateway address with its prefix length, such as 198.51.100.1/24; repeat for more")
	}
	return func(ctx context.Context, client *protocol.EngineClient, names []string) (reply, error) {
		shown := func(ns protocol.Namespace, err error) (reply, error) {
			return func(w io.Writer, asJSON bool) error {
				if err := showNamespaces(w, asJSON, ns, []protocol.Namespace{ns}); err != nil || asJSON {
					return err
				}
				for _, warning := range ns.Warnings {
					fmt.Fprintf(stderr, "warning: %s\n", warning.Message)
				}
				return nil
			}, err
		}
		switch {
		case command == "ls" && len(names) == 0:
			namespaces, err := client.Namespaces(ctx)
			return func(w io.Writer, asJSON bool) error {
				return showNamespaces(w, asJSON, protocol.NamespaceList{Namespaces: namespaces}, namespaces)
			}, err
		case command == "create" && len(names) == 1:
			return shown(client.CreateNamespace(ctx, names[0], protocol.NamespaceSpec{Gateways: gateways}))
		case command == "up" && len(names) == 1:
			return shown(client.MakeNetwork(ctx, names[0]))
		case command == "rm" && len(names) == 1:
			return nil, client.RemoveNamespace(ctx, names[0])
		default:
			return nil, errUsage
		}
	}
}

// serverCommand declares a server command's flags, and returns what sends its request.
func (l *commandLine) serverCommand(command string, flags *pflag.FlagSet) request {
	var (
		spec        protocol.ServerSpec
		description string
		offer       string
		checksum    string
		noWait      bool
		keys        stringList
		namespace   string
		address     addrFlag
		resolver    addrFlag
	)
	switch command {
	case "create":
		flags.StringVarP(&spec.Namespace, "namespace", "n", "", "the namespace the server is in")
		flags.StringVar(&spec.Name, "name", "", "the server's name, unique in its namespace, and its hostname; optional")
		flags.StringVar(&spec.Image, "image", "", "a qcow2 or raw image at a local path or HTTPS URL")
		flags.StringVar(&checksum, "image-checksum", "", "SHA-256 or SHA-512 digest in hexadecimal")
		flags.BoolVar(&noWait, "no-wait", false, "skip waiting for SSH (automatic with --json)")
		flags.StringVar(&offer, "offer", "single", "a sample server from server offers")
		flags.StringVar(&description, "description", "", "a JSON hardware description instead of an offer")
		flags.Var(&address, "address", "the server's address (default: first free address in the namespace)")
		flags.Var(&keys, "ssh-key", "a public key file for root; repeat for more (default: ~/.ssh/*.pub)")
		flags.Var(&resolver, "resolver", "the DNS server the server uses (default: its namespace's DNS service, on the first gateway)")
	case "ls":
		flags.StringVarP(&namespace, "namespace", "n", "", "list only this namespace's servers")
	}
	return func(ctx context.Context, client *protocol.EngineClient, names []string) (reply, error) {
		shown := func(s protocol.Server, err error) (reply, error) {
			return func(w io.Writer, asJSON bool) error { return showServers(w, asJSON, s, []protocol.Server{s}) }, err
		}
		switch {
		case command == "create" && len(names) == 0:
			if flags.Changed("offer") && flags.Changed("description") {
				return nil, wrongUse("give either --offer or --description, not both")
			}
			if err := completeSpec(&spec, description, offer, keys, address, resolver); err != nil {
				return nil, err
			}
			progress := l.stderr
			if asJSON, _ := flags.GetBool("json"); asJSON {
				progress = io.Discard
			}
			return orderServer(ctx, client, spec, checksum, noWait, len(keys) == 0, progress)
		case command == "offers" && len(names) <= 1:
			return l.serverOffers(ctx, names)
		case command == "ls" && len(names) == 0:
			servers, err := client.Servers(ctx, namespace)
			return func(w io.Writer, asJSON bool) error {
				return showServers(w, asJSON, protocol.ServerList{Servers: servers}, servers)
			}, err
		case command == "show" && len(names) == 1:
			s, err := client.Server(ctx, names[0])
			return func(w io.Writer, asJSON bool) error { return showServer(w, asJSON, s) }, err
		case command == "start" && len(names) == 1:
			return shown(client.StartServer(ctx, names[0]))
		case command == "stop" && len(names) == 1:
			return shown(client.StopServer(ctx, names[0]))
		case command == "reset" && len(names) == 1:
			return shown(client.ResetServer(ctx, names[0]))
		case command == "rm" && len(names) == 1:
			return nil, client.RemoveServer(ctx, names[0])
		default:
			return nil, errUsage
		}
	}
}

// vswitchCommand declares a vSwitch command's flags, and returns what sends its request.
func vswitchCommand(command string, flags *pflag.FlagSet) request {
	var (
		spec      protocol.ProviderVSwitchSpec
		gateways  gatewayList
		namespace string
	)
	switch command {
	case "create":
		flags.StringVarP(&spec.Namespace, "namespace", "n", "", "the namespace the vSwitch is in")
		flags.StringVar(&spec.Name, "name", "", "the vSwitch's name, unique in its namespace; optional")
		flags.IntVar(&spec.VLAN, "vlan", 0, "the vSwitch's VLAN ID, "+vlanRange)
		flags.Var(&gateways, "gateway", "the workstation's gateway on a subnet, such as 192.0.2.1/24; repeat for more")
	case "ls":
		flags.StringVarP(&namespace, "namespace", "n", "", "list only this namespace's vSwitches")
	}
	return func(ctx context.Context, client *protocol.EngineClient, names []string) (reply, error) {
		shown := func(v protocol.ProviderVSwitch, err error) (reply, error) {
			return func(w io.Writer, asJSON bool) error {
				return showVSwitches(w, asJSON, v, []protocol.ProviderVSwitch{v})
			}, err
		}
		switch {
		case command == "create" && len(names) == 0:
			switch {
			case spec.Namespace == "":
				return nil, wrongUse("vswitch create needs --namespace")
			case spec.VLAN == 0:
				return nil, wrongUse("vswitch create needs --vlan, a VLAN ID from %d to %d", protocol.MinVLAN, protocol.MaxVLAN)
			case len(gateways) == 0:
				return nil, wrongUse("vswitch create needs at least one --gateway, such as --gateway 192.0.2.1/24")
			}
			spec.Gateways = gateways
			return shown(client.CreateVSwitch(ctx, spec))
		case command == "ls" && len(names) == 0:
			switches, err := client.VSwitches(ctx, namespace)
			return func(w io.Writer, asJSON bool) error {
				return showVSwitches(w, asJSON, protocol.ProviderVSwitchList{VSwitches: switches}, switches)
			}, err
		case command == "show" && len(names) == 1:
			v, err := client.VSwitch(ctx, names[0])
			if err != nil {
				return nil, err
			}
			servers, err := client.Servers(ctx, v.Namespace)
			return func(w io.Writer, asJSON bool) error { return showVSwitch(w, asJSON, v, servers) }, err
		case command == "attach" && len(names) == 2:
			return shown(client.Attach(ctx, names[0], names[1]))
		case command == "detach" && len(names) == 2:
			return shown(client.Detach(ctx, names[0], names[1]))
		case command == "rm" && len(names) == 1:
			return nil, client.RemoveVSwitch(ctx, names[0])
		default:
			return nil, errUsage
		}
	}
}

// serviceCommand declares a service command's flags, and returns what sends its request.
func (l *commandLine) serviceCommand(command string, flags *pflag.FlagSet) request {
	var namespace string
	flags.StringVarP(&namespace, "namespace", "n", "", "the namespace the service is in")
	return func(ctx context.Context, client *protocol.EngineClient, names []string) (reply, error) {
		shown := func(s protocol.Service, err error) (reply, error) {
			return func(w io.Writer, asJSON bool) error { return showService(w, asJSON, s) }, err
		}
		if command == "ls" && len(names) == 0 {
			services, err := client.Services(ctx, namespace)
			return func(w io.Writer, asJSON bool) error {
				return showServices(w, asJSON, protocol.ServiceList{Services: services}, services)
			}, err
		}
		if len(names) != 1 || !slices.Contains([]string{"show", "env", "start", "stop", "rm"}, command) {
			return nil, errUsage
		}
		if namespace == "" {
			return nil, wrongUse("service %s needs --namespace", command)
		}
		kind := protocol.ServiceKind(names[0])
		switch command {
		case "env":
			if kind != protocol.ServiceS3 {
				return nil, errUsage
			}
			s, err := client.Service(ctx, namespace, kind)
			return func(w io.Writer, _ bool) error {
				if s.State != protocol.ServiceRunning {
					fmt.Fprintf(l.stderr, "s3 is %s: autark8s-dev service start s3 --namespace %s\n", s.State, namespace)
				}
				return showS3Env(w, s)
			}, err
		case "show":
			return shown(client.Service(ctx, namespace, kind))
		case "start":
			return shown(client.StartService(ctx, namespace, kind))
		case "stop":
			return shown(client.StopService(ctx, namespace, kind))
		default:
			return nil, client.RemoveService(ctx, namespace, kind)
		}
	}
}

// zoneCommand declares a zone command's flags, and returns what sends its request.
func zoneCommand(command string, flags *pflag.FlagSet) request {
	var namespace string
	flags.StringVarP(&namespace, "namespace", "n", "", "the namespace whose DNS service holds the zone")
	return func(ctx context.Context, client *protocol.EngineClient, names []string) (reply, error) {
		var zones []string
		var err error
		switch {
		case namespace == "" && slices.Contains([]string{"add", "ls", "rm"}, command):
			return nil, wrongUse("zone %s needs --namespace", command)
		case command == "ls" && len(names) == 0:
			zones, err = client.Zones(ctx, namespace)
		case command == "add" && len(names) == 1:
			zones, err = client.AddZone(ctx, namespace, names[0])
		case command == "rm" && len(names) == 1:
			zones, err = client.RemoveZone(ctx, namespace, names[0])
		default:
			return nil, errUsage
		}
		return func(w io.Writer, asJSON bool) error { return showZones(w, asJSON, zones) }, err
	}
}

// recordCommand sends a record request and reports an absent name on standard error.
func (l *commandLine) recordCommand(command string, flags *pflag.FlagSet) request {
	namespace := flags.StringP("namespace", "n", "", "the namespace whose DNS service holds the record")
	return func(ctx context.Context, client *protocol.EngineClient, names []string) (reply, error) {
		if *namespace == "" {
			return nil, wrongUse("record %s needs --namespace", command)
		}
		switch {
		case command == "ls" && len(names) == 0:
			records, err := client.Records(ctx, *namespace)
			return func(w io.Writer, asJSON bool) error { return showRecords(w, asJSON, records) }, err
		case command == "add" && len(names) == 2:
			change, err := client.AddRecord(ctx, *namespace, names[0], names[1])
			return func(w io.Writer, asJSON bool) error {
				if asJSON {
					return printJSON(w, change)
				}
				if change.Changed {
					_, err := fmt.Fprintf(w, "Added %s %s\n", change.Name, names[1])
					return err
				}
				_, err := fmt.Fprintf(w, "%s already points to %s\n", change.Name, names[1])
				return err
			}, err
		case command == "rm" && len(names) == 1:
			// The message below stands in for the notice every rm gets.
			change, err := client.OnNothingRemoved(nil).RemoveRecord(ctx, *namespace, names[0])
			return func(w io.Writer, asJSON bool) error {
				if !change.Changed {
					fmt.Fprintf(l.stderr, "%s has no IPv4 addresses, nothing removed\n", change.Name)
				}
				if asJSON {
					return printJSON(w, change)
				}
				if !change.Changed {
					return nil
				}
				_, err := fmt.Fprintf(w, "Removed %s %s\n", change.Name, strings.Join(change.Removed, ", "))
				return err
			}, err
		default:
			return nil, errUsage
		}
	}
}

// repoCommand declares a repository command's flags, and returns what sends its request.
func repoCommand(command string, flags *pflag.FlagSet) request {
	var namespace string
	flags.StringVarP(&namespace, "namespace", "n", "", "the namespace whose Git service holds the repository")
	return func(ctx context.Context, client *protocol.EngineClient, names []string) (reply, error) {
		var repositories []protocol.Repository
		var err error
		switch {
		case namespace == "" && slices.Contains([]string{"add", "ls", "rm"}, command):
			return nil, wrongUse("repo %s needs --namespace", command)
		case command == "ls" && len(names) == 0:
			repositories, err = client.Repositories(ctx, namespace)
		case command == "add" && len(names) == 1:
			repositories, err = client.AddRepository(ctx, namespace, names[0])
		case command == "rm" && len(names) == 1:
			repositories, err = client.RemoveRepository(ctx, namespace, names[0])
		default:
			return nil, errUsage
		}
		return func(w io.Writer, asJSON bool) error { return showRepositories(w, asJSON, repositories) }, err
	}
}

// gitKeyCommand declares a Git key command's flags, and returns what sends its request.
func gitKeyCommand(command string, flags *pflag.FlagSet) request {
	var namespace, keyFile, access string
	flags.StringVarP(&namespace, "namespace", "n", "", "the namespace whose Git service holds the key")
	if command == "add" {
		flags.StringVar(&keyFile, "key", "", "a file of one public key")
		flags.StringVar(&access, "access", "", "read or write")
	}
	return func(ctx context.Context, client *protocol.EngineClient, names []string) (reply, error) {
		var keys []protocol.GitKey
		var err error
		switch {
		case namespace == "" && slices.Contains([]string{"add", "ls", "rm"}, command):
			return nil, wrongUse("git-key %s needs --namespace", command)
		case command == "ls" && len(names) == 0:
			keys, err = client.GitKeys(ctx, namespace)
		case command == "add" && len(names) == 1:
			spec, specErr := gitKeySpec(keyFile, access)
			if specErr != nil {
				return nil, specErr
			}
			keys, err = client.AddGitKey(ctx, namespace, names[0], spec)
		case command == "rm" && len(names) == 1:
			keys, err = client.RemoveGitKey(ctx, namespace, names[0])
		default:
			return nil, errUsage
		}
		return func(w io.Writer, asJSON bool) error { return showGitKeys(w, asJSON, keys) }, err
	}
}

// bucketCommand declares a bucket command's flags, and returns what sends its request.
func bucketCommand(command string, flags *pflag.FlagSet) request {
	var namespace, versioning string
	var objectLock bool
	flags.StringVarP(&namespace, "namespace", "n", "", "the namespace whose S3 service holds the bucket")
	switch command {
	case "add":
		flags.BoolVar(&objectLock, "object-lock", false, "make the bucket with object lock, which turns its versioning on")
	case "set":
		flags.StringVar(&versioning, "versioning", "", "on or suspended")
	}
	return func(ctx context.Context, client *protocol.EngineClient, names []string) (reply, error) {
		var buckets []protocol.Bucket
		var err error
		switch {
		case namespace == "" && slices.Contains([]string{"add", "set", "ls", "rm"}, command):
			return nil, wrongUse("bucket %s needs --namespace", command)
		case command == "ls" && len(names) == 0:
			buckets, err = client.Buckets(ctx, namespace)
		case command == "add" && len(names) == 1:
			buckets, err = client.AddBucket(ctx, namespace, names[0], protocol.BucketSpec{ObjectLock: objectLock})
		case command == "set" && len(names) == 1:
			asked := protocol.Versioning(versioning)
			if asked != protocol.VersioningOn && asked != protocol.VersioningSuspended {
				return nil, wrongUse("bucket set needs --versioning on or --versioning suspended")
			}
			buckets, err = client.SetBucketVersioning(ctx, namespace, names[0], asked)
		case command == "rm" && len(names) == 1:
			buckets, err = client.RemoveBucket(ctx, namespace, names[0])
		default:
			return nil, errUsage
		}
		return func(w io.Writer, asJSON bool) error { return showBuckets(w, asJSON, buckets) }, err
	}
}

// userCommand declares a user command's flags, and returns what sends its request.
func userCommand(command string, flags *pflag.FlagSet) request {
	var namespace string
	var roles stringList
	var spec protocol.UserSpec
	flags.StringVarP(&namespace, "namespace", "n", "", "the namespace whose OIDC service signs the user in")
	if command == "add" {
		flags.Var(&roles, "role", "a role of the user; repeat for more")
		flags.StringVar(&spec.Email, "email", "", "the user's email address")
	}
	return func(ctx context.Context, client *protocol.EngineClient, names []string) (reply, error) {
		var users []protocol.User
		var err error
		switch {
		case namespace == "" && slices.Contains([]string{"add", "ls", "rm"}, command):
			return nil, wrongUse("user %s needs --namespace", command)
		case command == "ls" && len(names) == 0:
			users, err = client.Users(ctx, namespace)
		case command == "add" && len(names) == 1:
			spec.Roles = roles
			users, err = client.AddUser(ctx, namespace, names[0], spec)
		case command == "rm" && len(names) == 1:
			users, err = client.RemoveUser(ctx, namespace, names[0])
		default:
			return nil, errUsage
		}
		return func(w io.Writer, asJSON bool) error { return showUsers(w, asJSON, users) }, err
	}
}

// caCommand returns what sends a root CA command's request.
func caCommand(command string) request {
	return func(ctx context.Context, client *protocol.EngineClient, names []string) (reply, error) {
		switch {
		case command == "show" && len(names) == 0:
			root, err := client.ShowCA(ctx)
			return func(w io.Writer, asJSON bool) error {
				if asJSON {
					return printJSON(w, root)
				}
				_, err := io.WriteString(w, root.Certificate)
				return err
			}, err
		case command == "rm" && len(names) == 0:
			return nil, client.RemoveCA(ctx)
		default:
			return nil, errUsage
		}
	}
}

// gitKeySpec reads a key file of one public key, and checks the access.
func gitKeySpec(keyFile, access string) (protocol.GitKeySpec, error) {
	switch {
	case keyFile == "":
		return protocol.GitKeySpec{}, wrongUse("git-key add needs --key, a file of one public key, such as ~/.ssh/id_ed25519.pub")
	case access != string(protocol.GitRead) && access != string(protocol.GitWrite):
		return protocol.GitKeySpec{}, wrongUse("git-key add needs --access read or --access write")
	}
	raw, err := os.ReadFile(keyFile)
	if err != nil {
		return protocol.GitKeySpec{}, wrongUse("the key file: %v", err)
	}
	if strings.Contains(string(raw), "PRIVATE KEY") {
		return protocol.GitKeySpec{}, wrongUse("%s is a private key: give its public key, such as %s.pub", keyFile, keyFile)
	}
	var keys []string
	for line := range strings.Lines(string(raw)) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			keys = append(keys, line)
		}
	}
	if len(keys) != 1 {
		return protocol.GitKeySpec{}, wrongUse("%s holds %d keys: give a file of one", keyFile, len(keys))
	}
	return protocol.GitKeySpec{Key: keys[0], Access: protocol.GitAccess(access)}, nil
}

func completeSpec(spec *protocol.ServerSpec, description, offer string, keyFiles stringList, address, resolver addrFlag) error {
	switch {
	case spec.Namespace == "":
		return wrongUse("server create needs --namespace")
	case spec.Image == "":
		return wrongUse("server create needs --image, the path of a base OS image")
	}
	spec.Address, spec.Resolver = address.Addr, resolver.Addr
	if !spec.Address.IsValid() && spec.Name == "" {
		spec.Name = "server"
	}
	if description != "" {
		raw, err := os.ReadFile(description)
		if err != nil {
			return wrongUse("the description: %v", err)
		}
		if !json.Valid(raw) {
			return wrongUse("the description %s is not JSON", description)
		}
		spec.Description = raw
	} else {
		raw, err := offerDescription(offer)
		if err != nil {
			return err
		}
		spec.Description = raw
	}
	if len(keyFiles) == 0 {
		return nil
	}
	return readKeys(spec, keyFiles)
}

func readKeys(spec *protocol.ServerSpec, keyFiles []string) error {
	for _, path := range keyFiles {
		raw, err := os.ReadFile(path)
		if err != nil {
			return wrongUse("the SSH key file: %v", err)
		}
		if strings.Contains(string(raw), "PRIVATE KEY") {
			return wrongUse("%s is a private key: give its public key, such as %s.pub", path, path)
		}
		for line := range strings.Lines(string(raw)) {
			if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
				spec.SSHKeys = append(spec.SSHKeys, line)
			}
		}
	}
	if len(spec.SSHKeys) == 0 {
		return wrongUse("no public keys found: give --ssh-key or run ssh-keygen -t ed25519")
	}
	return nil
}

// report prints a failure without terminal controls, or as the protocol's error body with --json, and returns the exit status 1.
func report(stderr io.Writer, asJSON bool, failure *protocol.Error) int {
	if asJSON {
		_ = json.NewEncoder(stderr).Encode(protocol.ErrorBody{Error: failure})
	} else {
		fmt.Fprintf(stderr, "autark8s-dev: %s\n", strings.Map(logRune, failure.Message))
	}
	return 1
}

type gatewayList []netip.Prefix

func (g *gatewayList) String() string { return fmt.Sprint(*g) }

func (g *gatewayList) Type() string { return "address/prefix" }

func (g *gatewayList) Set(value string) error {
	prefix, err := netip.ParsePrefix(value)
	if err != nil {
		return fmt.Errorf("%q is not an address with a prefix length, such as 198.51.100.1/24", value)
	}
	*g = append(*g, prefix)
	return nil
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

func (s *stringList) Type() string { return "string" }

func (s *stringList) Set(value string) error {
	*s = append(*s, value)
	return nil
}

type addrFlag struct{ netip.Addr }

func (a *addrFlag) String() string {
	if !a.IsValid() {
		return ""
	}
	return a.Addr.String()
}

func (a *addrFlag) Type() string { return "address" }

func (a *addrFlag) Set(value string) error {
	addr, err := netip.ParseAddr(value)
	if err != nil {
		return fmt.Errorf("%q is not an IP address, such as 198.51.100.10", value)
	}
	a.Addr = addr
	return nil
}

// explain says what failed, and for an engine that cannot be reached, what to do next.
func explain(err error, socket string) *protocol.Error {
	var answer *protocol.Error
	if errors.As(err, &answer) {
		return answer
	}
	var unreached *protocol.DialError
	if !errors.As(err, &unreached) {
		return &protocol.Error{Code: protocol.CodeInternal, Message: err.Error()}
	}
	unavailable := func(format string, args ...any) *protocol.Error {
		return &protocol.Error{Code: protocol.CodeUnavailable, Source: protocol.SourceEngine, Message: fmt.Sprintf(format, args...)}
	}
	switch unreached.Reason {
	case protocol.SocketMissing:
		return unavailable("the engine's socket %s does not exist: install the dev platform as dev-platform/README.md says, then run: systemctl --user start autark8s-dev-engined.socket", socket)
	case protocol.SocketDenied:
		return unavailable("you may not open the engine's socket %s: it is open only to the user the engine runs as, so run autark8s-dev as that user, not with sudo", socket)
	case protocol.SocketRefused:
		return unavailable("the engine's socket %s refuses connections: see systemctl --user status autark8s-dev-engined.socket and journalctl --user -u autark8s-dev-engined.service", socket)
	default:
		return unavailable("the engine cannot be reached on %s: %v", socket, err)
	}
}
