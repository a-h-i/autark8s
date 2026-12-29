// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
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

func nameScope(cmd *cobra.Command) string {
	if cmd.Flags().Changed("namespace") || cmd.Name() == "rm" {
		ns, _ := cmd.Flags().GetString("namespace")
		return ns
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
	ns := nameScope(cmd)
	if cmd.Flags().Changed("namespace") && ns == "" {
		return &protocol.Error{Code: protocol.CodeInvalid, Message: "--namespace needs a name"}
	}
	if cmd.Name() == "rm" && ns == "" {
		if validID(kind, args[0]) {
			return nil
		}
		return &protocol.Error{Code: protocol.CodeInvalid, Message: "removing by name needs an explicit --namespace (-n)"}
	}
	item, err := lookup(ctx, client, kind, args[0], ns, cmd.Flags().Changed("namespace"))
	if err != nil {
		return err
	}
	args[0] = item.id
	if count == 2 {
		server, err := lookup(ctx, client, "server", args[1], item.namespace, true)
		if err != nil {
			return err
		}
		args[1] = server.id
	}
	return nil
}

func lookup(ctx context.Context, client *protocol.EngineClient, kind, value, ns string, explicit bool) (resource, error) {
	var items []resource
	if kind == "server" {
		list, err := client.Servers(ctx, "")
		if err != nil {
			return resource{}, err
		}
		for _, s := range list {
			items = append(items, resource{s.ID, s.Name, s.Namespace})
		}
	} else {
		list, err := client.VSwitches(ctx, "")
		if err != nil {
			return resource{}, err
		}
		for _, v := range list {
			items = append(items, resource{v.ID, v.Name, v.Namespace})
		}
	}
	return selectResource(items, kind, value, ns, explicit)
}

func selectResource(items []resource, kind, value, ns string, explicit bool) (resource, error) {
	var match resource
	var namespaces []string
	for _, item := range items {
		if value != "" && item.id == value {
			if explicit && item.namespace != ns {
				return resource{}, &protocol.Error{Code: protocol.CodeConflict, Message: fmt.Sprintf("%s is in namespace %s, outside namespace %s", value, item.namespace, ns)}
			}
			return item, nil
		}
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
		return resource{}, &protocol.Error{Code: protocol.CodeNotFound, Message: fmt.Sprintf("there is no %s %q%s", kind, value, where)}
	case 1:
		if !validID(kind, match.id) || match.namespace == "" {
			return resource{}, &protocol.Error{Code: protocol.CodeInvalid, Message: "engine returned an incomplete " + kind}
		}
		return match, nil
	default:
		return resource{}, &protocol.Error{Code: protocol.CodeConflict, Message: fmt.Sprintf("choose a namespace for %s %q with --namespace: %s", kind, value, strings.Join(namespaces, ", "))}
	}
}
