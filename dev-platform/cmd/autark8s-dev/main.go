// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command autark8s-dev operates the dev platform's engine through its socket.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"strings"
	"syscall"
	"text/tabwriter"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

const usage = "Usage: autark8s-dev namespace <command>\n\n" +
	"Commands:\n" +
	"  namespace create <name> --gateway <address/prefix> [--gateway ...] [--json]\n" +
	"      record a namespace and make its network\n" +
	"  namespace ls [--json]\n" +
	"      list every namespace, and whether its network is on the workstation\n" +
	"  namespace up <name> [--json]\n" +
	"      make a namespace's network again, as after a restart of the workstation\n" +
	"  namespace rm <name> [--json]\n" +
	"      remove a namespace's network, then the namespace\n"

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

// run carries out one command and returns its exit status: 0 done, 1 failed, 2 used wrongly.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		fmt.Fprint(stdout, usage)
		return 0
	}
	if len(args) < 2 || args[0] != "namespace" {
		fmt.Fprint(stderr, usage)
		return 2
	}
	command, rest := args[1], args[2:]
	flags := flag.NewFlagSet("autark8s-dev namespace "+command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, usage) }
	asJSON := flags.Bool("json", false, "print JSON for scripts")
	var gateways gatewayList
	if command == "create" {
		flags.Var(&gateways, "gateway", "a gateway address with its prefix length, such as 198.51.100.1/24; repeat for more")
	}
	names, err := parse(flags, rest)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if command == "create" && len(gateways) == 0 {
		fmt.Fprintln(stderr, "autark8s-dev: namespace create needs at least one --gateway, such as --gateway 198.51.100.1/24")
		return 2
	}
	socket, err := protocol.EngineSocket()
	if err != nil {
		return report(stderr, *asJSON, &protocol.Error{Code: protocol.CodeUnavailable, Source: protocol.SourceEngine, Message: err.Error()})
	}
	client := protocol.NewEngineClient(socket)
	switch {
	case command == "ls" && len(names) == 0:
		var namespaces []protocol.Namespace
		if namespaces, err = client.Namespaces(ctx); err == nil {
			err = show(stdout, *asJSON, protocol.NamespaceList{Namespaces: namespaces}, namespaces)
		}
	case command == "create" && len(names) == 1:
		var ns protocol.Namespace
		if ns, err = client.CreateNamespace(ctx, names[0], protocol.NamespaceSpec{Gateways: gateways}); err == nil {
			err = show(stdout, *asJSON, ns, []protocol.Namespace{ns})
		}
	case command == "up" && len(names) == 1:
		var ns protocol.Namespace
		if ns, err = client.MakeNetwork(ctx, names[0]); err == nil {
			err = show(stdout, *asJSON, ns, []protocol.Namespace{ns})
		}
	case command == "rm" && len(names) == 1:
		err = client.RemoveNamespace(ctx, names[0])
	default:
		fmt.Fprint(stderr, usage)
		return 2
	}
	if err != nil {
		return report(stderr, *asJSON, explain(err, socket))
	}
	return 0
}

// report prints a failure, as the protocol's error body with --json, and returns the exit status 1.
func report(stderr io.Writer, asJSON bool, failure *protocol.Error) int {
	if asJSON {
		_ = json.NewEncoder(stderr).Encode(protocol.ErrorBody{Error: failure})
	} else {
		fmt.Fprintf(stderr, "autark8s-dev: %s\n", failure.Message)
	}
	return 1
}

// parse reads flags wherever they stand among the arguments, and returns the arguments that are not flags.
func parse(flags *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		if flags.NArg() == 0 {
			return positional, nil
		}
		positional = append(positional, flags.Arg(0))
		args = flags.Args()[1:]
	}
}

type gatewayList []netip.Prefix

func (g *gatewayList) String() string { return fmt.Sprint(*g) }

func (g *gatewayList) Set(value string) error {
	prefix, err := netip.ParsePrefix(value)
	if err != nil {
		return fmt.Errorf("%q is not an address with a prefix length, such as 198.51.100.1/24", value)
	}
	*g = append(*g, prefix)
	return nil
}

// show writes the answer as JSON, or the namespaces as a table.
func show(w io.Writer, asJSON bool, answer any, namespaces []protocol.Namespace) error {
	if asJSON {
		encoder := json.NewEncoder(w)
		encoder.SetIndent("", "  ")
		return encoder.Encode(answer)
	}
	table := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	fmt.Fprintln(table, "NAME\tNETWORK\tGATEWAYS\tSTATUS")
	for _, ns := range namespaces {
		gateways := make([]string, len(ns.Gateways))
		for i, gateway := range ns.Gateways {
			gateways[i] = gateway.String()
		}
		fmt.Fprintf(table, "%s\t%d\t%s\t%s\n", ns.Name, ns.Network, strings.Join(gateways, ","), status(ns))
	}
	return table.Flush()
}

// status is "up" or "down" for the namespace's network, or "creating" for a namespace not yet created.
func status(ns protocol.Namespace) string {
	switch {
	case ns.State == protocol.NamespaceCreating:
		return "creating"
	case ns.NetworkExists:
		return "up"
	default:
		return "down"
	}
}

// explain says what failed, and for an engine that cannot be reached, what to do next.
func explain(err error, socket string) *protocol.Error {
	var answer *protocol.Error
	if errors.As(err, &answer) {
		return answer
	}
	var op *net.OpError
	if !errors.As(err, &op) || op.Op != "dial" {
		return &protocol.Error{Code: protocol.CodeInternal, Message: err.Error()}
	}
	unavailable := func(format string, args ...any) *protocol.Error {
		return &protocol.Error{Code: protocol.CodeUnavailable, Source: protocol.SourceEngine, Message: fmt.Sprintf(format, args...)}
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return unavailable("the engine's socket %s does not exist: install the engine's user units as dev-platform/README.md says, then run: systemctl --user enable --now autark8s-dev-engined.socket", socket)
	case errors.Is(err, fs.ErrPermission):
		return unavailable("you may not open the engine's socket %s: it is open only to the user the engine runs as, so run autark8s-dev as that user, not with sudo", socket)
	case errors.Is(err, syscall.ECONNREFUSED):
		return unavailable("the engine's socket %s refuses connections: see systemctl --user status autark8s-dev-engined.socket and journalctl --user -u autark8s-dev-engined.service", socket)
	default:
		return unavailable("the engine cannot be reached on %s: %v", socket, err)
	}
}
