// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

func terminalInput(stderr io.Writer) io.Reader {
	out, ok := stderr.(*os.File)
	if ok && term.IsTerminal(int(out.Fd())) && term.IsTerminal(int(os.Stdin.Fd())) {
		return os.Stdin
	}
	return nil
}

func (l *commandLine) confirmRemoval(cmd *cobra.Command, send request) request {
	flags := cmd.Flags()
	if l.input == nil || flags.Lookup("yes") == nil {
		return send
	}
	yes, _ := flags.GetBool("yes")
	if yes {
		return send
	}
	noun := cmd.Parent().Name()
	ns, _ := flags.GetString("namespace")
	return func(ctx context.Context, c *protocol.EngineClient, args []string) (reply, error) {
		if len(args) != 1 || flags.Lookup("namespace") != nil && ns == "" {
			return send(ctx, c, args)
		}
		preview := func() (string, error) { return removal(ctx, c, noun, ns, args[0]) }
		question, err := preview()
		if errors.Is(err, errAbsent) {
			fmt.Fprintln(l.stderr, "nothing removed")
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if question == "" {
			return send(ctx, c, args)
		}
		if _, err := fmt.Fprintf(l.stderr, "%s [y/N] ", question); err != nil {
			return nil, err
		}
		if !accept(ctx, l.input) {
			return nil, errors.New("cancelled, nothing removed")
		}
		current, err := preview()
		if err != nil {
			return nil, err
		}
		if current != question {
			return nil, errors.New("what would be removed changed, nothing removed. Run the command again")
		}
		return send(ctx, c, args)
	}
}

func accept(ctx context.Context, in io.Reader) bool {
	answer := make(chan bool, 1)
	go func() {
		line, err := bufio.NewReader(in).ReadString('\n')
		word := strings.ToLower(strings.TrimSpace(line))
		answer <- err == nil && (word == "y" || word == "yes")
	}()
	select {
	case <-ctx.Done():
		return false
	case ok := <-answer:
		return ok
	}
}

func label(name, id string) string {
	if name == "" {
		return id
	}
	return name + " (" + id + ")"
}

func removal(ctx context.Context, c *protocol.EngineClient, noun, ns, name string) (string, error) {
	switch noun {
	case "server":
		s, err := c.Server(ctx, name)
		if err != nil {
			return "", lookupFailure(err)
		}
		if s.ID != name || s.Namespace == "" {
			return "", errors.New("cannot identify the server")
		}
		return fmt.Sprintf("Cut power to %s in %s and delete all its drives?", label(s.Name, s.ID), s.Namespace), nil
	case "repo", "zone":
		lookup := c.RepositoryRemoval
		if noun == "zone" {
			lookup = c.ZoneRemoval
		}
		target, err := lookup(ctx, ns, name)
		if err != nil {
			return "", err
		}
		if target.Name == "" {
			return "", errors.New("cannot identify the removal target")
		}
		if !target.Present {
			return "", errAbsent
		}
		if noun == "zone" {
			return fmt.Sprintf("Delete zone %s and all its records?", target.Name), nil
		}
		return fmt.Sprintf("Delete repository %s in %s and its entire history?", target.Name, ns), nil
	case "namespace":
		return namespaceRemoval(ctx, c, name)
	case "service":
		kind := protocol.ServiceKind(name)
		if kind == protocol.ServiceDNS || !slices.Contains(protocol.ServiceKinds, kind) {
			return "", nil
		}
		services, err := c.Services(ctx, ns)
		if err != nil {
			return "", err
		}
		for _, s := range services {
			if s.Kind == kind && s.Namespace == ns {
				loss, err := serviceLoss(ctx, c, s)
				return fmt.Sprintf("In %s, remove %s?", ns, loss), err
			}
		}
		return "", errAbsent
	}
	return "", errors.New("unknown removal")
}

var errAbsent = errors.New("nothing removed")

func lookupFailure(err error) error {
	var failure *protocol.Error
	if errors.As(err, &failure) && failure.Code == protocol.CodeNotFound && failure.Source == protocol.SourceEngine {
		return errAbsent
	}
	return err
}

func namespaceRemoval(ctx context.Context, c *protocol.EngineClient, ns string) (string, error) {
	servers, err := c.Servers(ctx, ns)
	if err != nil {
		return "", lookupFailure(err)
	}
	services, err := c.Services(ctx, ns)
	if err != nil {
		return "", err
	}
	if servers == nil || services == nil {
		return "", errors.New("incomplete namespace inventory")
	}
	var losses []string
	for _, s := range servers {
		if s.ID == "" || s.Namespace != ns {
			return "", errors.New("cannot identify a server in the namespace")
		}
		losses = append(losses, "server "+label(s.Name, s.ID)+" and all its drives")
	}
	for _, s := range services {
		if s.Namespace != ns {
			return "", errors.New("cannot identify a service in the namespace")
		}
		if s.Kind == protocol.ServiceDNS {
			if len(s.Zones) == 0 {
				return "", errors.New("cannot determine the namespace suffix")
			}
			if len(s.Zones) > 1 {
				losses = append(losses, "zones and all their records: "+strings.Join(s.Zones[1:], ", "))
			}
			continue
		}
		loss, err := serviceLoss(ctx, c, s)
		if err != nil {
			return "", err
		}
		losses = append(losses, loss)
	}
	if len(losses) == 0 {
		return "", nil
	}
	switches, err := c.VSwitches(ctx, ns)
	if err != nil {
		return "", err
	}
	for _, v := range switches {
		losses = append(losses, "vSwitch "+label(v.Name, v.ID))
	}
	return "Removing namespace " + ns + " deletes its network, DNS records and\n  " + strings.Join(losses, "\n  ") + "\nProceed?", nil
}

func serviceLoss(ctx context.Context, c *protocol.EngineClient, s protocol.Service) (string, error) {
	switch s.Kind {
	case protocol.ServiceGit:
		repos, err := c.Repositories(ctx, s.Namespace)
		if err != nil {
			return "", err
		}
		var names []string
		for _, r := range repos {
			names = append(names, r.Name)
		}
		return including("Git with all repositories, history and keys", names), nil
	case protocol.ServiceS3:
		loss := "S3 with its keys and all buckets, including locked objects"
		if s.State != protocol.ServiceRunning {
			return loss, nil
		}
		buckets, err := c.Buckets(ctx, s.Namespace)
		if err != nil {
			return "", err
		}
		var names []string
		for _, b := range buckets {
			names = append(names, b.Name)
		}
		return including(loss, names), nil
	case protocol.ServiceACME:
		return "ACME with its CA, key and accounts", nil
	case protocol.ServiceRegistry:
		return "the registry with all images and its password", nil
	case protocol.ServiceOIDC:
		users, err := c.Users(ctx, s.Namespace)
		if err != nil {
			return "", err
		}
		var names []string
		for _, u := range users {
			names = append(names, u.Name)
		}
		return including("OIDC with its signing key and all users", names), nil
	}
	return "", fmt.Errorf("unknown service %q", s.Kind)
}

func including(loss string, names []string) string {
	if len(names) == 0 {
		return loss
	}
	return loss + " (" + strings.Join(names, ", ") + ")"
}
