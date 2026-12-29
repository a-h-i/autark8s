// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

type resource struct {
	id, name, namespace string
}

var serverID = regexp.MustCompile("^srv-[0-9a-f]{4}$")
var switchID = regexp.MustCompile("^vsw-[0-9a-f]{4}$")

func validID(kind, id string) bool {
	if kind == "server" {
		return serverID.MatchString(id)
	}
	return switchID.MatchString(id)
}

func resourceArguments(kind, verb string) int {
	switch kind + " " + verb {
	case "vswitch attach", "vswitch detach":
		return 2
	case "vswitch show", "vswitch rm", "server show", "server start", "server stop", "server reset", "server rm", "server console":
		return 1
	default:
		return 0
	}
}

func addNameFlags(group *cobra.Command) {
	for _, cmd := range group.Commands() {
		if resourceArguments(group.Name(), cmd.Name()) == 0 {
			continue
		}
		usage := "limit names to this namespace (default: AUTARK8S_DEV_NAMESPACE)"
		if cmd.Name() == "rm" {
			usage = "required when removing by name"
		}
		cmd.Flags().StringP("namespace", "n", "", usage)
	}
}

func nameScope(cmd *cobra.Command, args []string) string {
	if cmd.Flags().Changed("namespace") || cmd.Name() == "rm" {
		ns, _ := cmd.Flags().GetString("namespace")
		return ns
	}
	if len(args) > 0 && validID(cmd.Parent().Name(), args[0]) {
		return ""
	}
	return os.Getenv("AUTARK8S_DEV_NAMESPACE")
}

func resolveArguments(ctx context.Context, cmd *cobra.Command, client *protocol.EngineClient, args []string) error {
	kind := cmd.Parent().Name()
	count := resourceArguments(kind, cmd.Name())
	if count == 0 {
		return chooseNamespace(ctx, cmd, client)
	}
	if len(args) != count {
		return errUsage
	}
	ns := nameScope(cmd, args)
	explicit := cmd.Flags().Changed("namespace")
	if explicit && ns == "" {
		return &protocol.Error{Code: protocol.CodeInvalid, Message: "--namespace needs a name"}
	}
	firstID := validID(kind, args[0])
	needsServer := count == 2 && !validID("server", args[1])
	if firstID && !explicit && !needsServer {
		return nil
	}
	if cmd.Name() == "rm" && !explicit {
		name := args[0]
		if !offered.MatchString(name) {
			name = "NAME"
		}
		return &protocol.Error{Code: protocol.CodeInvalid, Message: fmt.Sprintf("to remove by name, give the namespace with autark8s-dev %s rm %s -n NAMESPACE (AUTARK8S_DEV_NAMESPACE does not count here)", kind, name)}
	}
	item, err := lookup(ctx, client, kind, args[0], ns)
	if err != nil {
		return err
	}
	args[0] = item.id
	if needsServer {
		server, err := lookup(ctx, client, "server", args[1], item.namespace)
		if err != nil {
			return err
		}
		args[1] = server.id
	}
	return nil
}

func lookup(ctx context.Context, client *protocol.EngineClient, kind, value, ns string) (resource, error) {
	if validID(kind, value) {
		var actual string
		if kind == "server" {
			server, err := client.Server(ctx, value)
			if err != nil {
				return resource{}, err
			}
			actual = server.Namespace
		} else {
			v, err := client.VSwitch(ctx, value)
			if err != nil {
				return resource{}, err
			}
			actual = v.Namespace
		}
		if ns != "" && actual != ns {
			return resource{}, &protocol.Error{Code: protocol.CodeConflict, Message: fmt.Sprintf("%s is in namespace %s, outside namespace %s", value, actual, ns)}
		}
		return resource{id: value, namespace: actual}, nil
	}
	var items []resource
	if kind == "server" {
		list, err := client.Servers(ctx, ns)
		if err != nil {
			return resource{}, err
		}
		for _, s := range list {
			items = append(items, resource{s.ID, s.Name, s.Namespace})
		}
	} else {
		list, err := client.VSwitches(ctx, ns)
		if err != nil {
			return resource{}, err
		}
		for _, v := range list {
			items = append(items, resource{v.ID, v.Name, v.Namespace})
		}
	}
	return selectResource(items, kind, value, ns)
}

func missingRemoval(cmd *cobra.Command, args []string, err error) bool {
	kind := cmd.Parent().Name()
	if cmd.Name() != "rm" || resourceArguments(kind, "rm") == 0 || len(args) != 1 || args[0] == "" {
		return false
	}
	var failure *protocol.Error
	if !errors.As(err, &failure) || failure.Code != protocol.CodeNotFound {
		return false
	}
	// A missing list names an absent namespace, while a missing ID names the target.
	return validID(kind, args[0]) || failure.Source == ""
}

func resourceLabel(kind string) string {
	if kind == "vswitch" {
		return "vSwitch"
	}
	return kind
}

func selectResource(items []resource, kind, value, ns string) (resource, error) {
	label := resourceLabel(kind)
	var match resource
	var namespaces []string
	for _, item := range items {
		if value != "" && item.name == value && (ns == "" || item.namespace == ns) {
			match = item
			namespaces = append(namespaces, item.namespace)
		}
	}
	switch len(namespaces) {
	case 0:
		where := ""
		if ns != "" {
			where = " in namespace " + ns
		}
		return resource{}, &protocol.Error{Code: protocol.CodeNotFound, Message: fmt.Sprintf("there is no %s %q%s, see autark8s-dev %s ls", label, value, where, kind)}
	case 1:
		return match, nil
	default:
		return resource{}, &protocol.Error{Code: protocol.CodeConflict, Message: fmt.Sprintf("choose a namespace for %s %q with --namespace: %s", label, value, strings.Join(namespaces, ", "))}
	}
}
