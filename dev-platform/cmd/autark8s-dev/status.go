// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/pflag"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// statusCommand reads both lists before printing so a failed request cannot look like an empty namespace.
func statusCommand(_ string, flags *pflag.FlagSet) request {
	namespace := flags.StringP("namespace", "n", "", "the namespace to show")
	return func(ctx context.Context, client *protocol.EngineClient, args []string) (reply, error) {
		if len(args) != 0 {
			return nil, errUsage
		}
		if *namespace == "" {
			return nil, wrongUse("status needs --namespace")
		}
		ns, err := client.Namespace(ctx, *namespace)
		if err != nil {
			return nil, err
		}
		servers, err := client.Servers(ctx, ns.Name)
		if err != nil {
			return nil, err
		}
		services, err := client.Services(ctx, ns.Name)
		if err != nil {
			return nil, err
		}
		return func(w io.Writer, _ bool) error { return showStatus(w, ns, servers, services) }, nil
	}
}

func showStatus(w io.Writer, ns protocol.Namespace, servers []protocol.Server, services []protocol.Service) error {
	table := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	network := namespaceStatus(ns)
	fmt.Fprintf(table, "Namespace %s: %s", ns.Name, network)
	if network != "up" {
		fmt.Fprintf(table, ". Bring it up with autark8s-dev namespace up %s", ns.Name)
	}
	fmt.Fprint(table, "\n\nSERVERS\n")
	var actions []string
	if len(servers) == 0 {
		fmt.Fprintln(table, "No servers. Replace IMAGE with a path or an HTTPS URL.")
		fmt.Fprintf(table, "autark8s-dev server create --namespace %s --image IMAGE\n", ns.Name)
	} else {
		fmt.Fprintln(table, "ID\tNAME\tSTATUS\tLOGIN")
	}
	for _, s := range servers {
		state := serverStatus(s)
		name := cmp.Or(s.Name, s.ID)
		login := ""
		switch state {
		case string(protocol.VMRunning):
			if network == "up" {
				login = "ssh root@" + s.Address.String()
			}
		case string(protocol.ServerCreating):
			actions = append(actions, fmt.Sprintf("%s is being created. If interrupted: autark8s-dev server start %s", name, s.ID))
		case string(protocol.ServerRemoving):
			actions = append(actions, fmt.Sprintf("%s is being removed. If interrupted: autark8s-dev server rm %s", name, s.ID))
		case string(protocol.VMStopped):
			actions = append(actions, fmt.Sprintf("%s is stopped: autark8s-dev server start %s", name, s.ID))
		case string(protocol.VMFailed):
			actions = append(actions, fmt.Sprintf("%s failed: autark8s-dev server console %s", name, s.ID))
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", s.ID, orNone(s.Name), state, login)
	}
	fmt.Fprint(table, "\nSERVICES\n")
	if len(services) == 0 {
		fmt.Fprintln(table, "No services.")
	} else {
		fmt.Fprintln(table, "KIND\tSTATUS\tENDPOINT")
	}
	for _, s := range services {
		endpoint := cmp.Or(s.Endpoint, s.Directory, s.Issuer, s.Address)
		fmt.Fprintf(table, "%s\t%s\t%s\n", s.Kind, serviceStatus(s), endpoint)
		start := fmt.Sprintf("autark8s-dev service start %s --namespace %s", s.Kind, ns.Name)
		if s.State == protocol.ServiceFailed {
			actions = append(actions, fmt.Sprintf("%s failed: autark8s-dev service logs %s --namespace %s, then %s", s.Kind, s.Kind, ns.Name, start))
		} else if s.State == protocol.ServiceRunning && certificateEnded(s) {
			actions = append(actions, fmt.Sprintf("%s's certificate ended: %s", s.Kind, start))
		}
	}
	if len(actions) > 0 {
		fmt.Fprintln(table, "\n"+strings.Join(actions, "\n"))
	}
	return table.Flush()
}
