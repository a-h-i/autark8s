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
	yes, _ := flags.GetBool("yes")
	if l.input == nil || flags.Lookup("yes") == nil || yes {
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
		if err != nil && err != errAbsent {
			return nil, err
		}
		if question == "" {
			return send(ctx, c, args)
		}
		if _, err := fmt.Fprintf(l.stderr, "%s [y/N] ", question); err != nil {
			return nil, err
		}
		if !l.accept(ctx) {
			return nil, errors.New("cancelled, nothing removed")
		}
		current, err := preview()
		if err != nil && err != errAbsent {
			return nil, err
		}
		if err == nil && current != question {
			return nil, errors.New("what would be removed changed, nothing removed. Run the command again")
		}
		return send(ctx, c, args)
	}
}

func (l *commandLine) accept(ctx context.Context) bool {
	answer := make(chan string, 1)
	go func() {
		line, err := bufio.NewReader(l.input).ReadString('\n')
		if err != nil {
			line = ""
		}
		answer <- line
	}()
	select {
	case <-ctx.Done():
		return false
	case line := <-answer:
		if line == "" {
			fmt.Fprintln(l.stderr)
		}
		word := strings.TrimSpace(line)
		return strings.EqualFold(word, "y") || strings.EqualFold(word, "yes")
	}
}

func missingRemoval(w io.Writer, cmd *cobra.Command, args []string) {
	kind := cmd.Parent().Name()
	switch kind {
	case "repo":
		kind = "repository"
	case "git-key":
		kind = "Git key"
	case "vswitch":
		kind = "vSwitch"
	case "ca":
		kind = "CA"
	}
	if len(args) > 0 {
		kind += fmt.Sprintf(" %q", args[0])
	}
	if ns, _ := cmd.Flags().GetString("namespace"); ns != "" {
		kind += " not found in namespace " + ns
	} else {
		kind += " not found"
	}
	fmt.Fprintln(w, kind+", nothing removed")
}

func label(name, id string) string {
	if name == "" {
		return id
	}
	return name + " (" + id + ")"
}

var errAbsent = errors.New("target absent")

func removal(ctx context.Context, c *protocol.EngineClient, noun, ns, name string) (string, error) {
	switch noun {
	case "server":
		s, err := c.Server(ctx, name)
		if err != nil {
			return "", targetError(err)
		}
		return fmt.Sprintf("Cut power to %s in %s and delete all its drives?", label(s.Name, s.ID), s.Namespace), nil
	case "repo":
		repos, err := c.Repositories(ctx, ns)
		if err != nil {
			return "", err
		}
		if !slices.ContainsFunc(repos, func(r protocol.Repository) bool { return r.Name == name }) {
			return "", errAbsent
		}
		return fmt.Sprintf("Delete repository %s in %s and its entire history?", name, ns), nil
	case "zone":
		zones, err := c.Zones(ctx, ns)
		if err != nil {
			return "", err
		}
		for i, zone := range zones {
			if i > 0 && (zone == name || zone == name+"."+zones[0]) {
				return fmt.Sprintf("Delete zone %s and all its records?", zone), nil
			}
		}
		return "", errAbsent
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
				return fmt.Sprintf("This removes the %s service in %s and everything it holds:\n  %s\nRemove it all?", name, ns, loss), err
			}
		}
		return "", errAbsent
	}
	return "", errors.New("unknown removal")
}

// A missing target still gets DELETE so the engine reports the outcome.
func targetError(err error) error {
	var failure *protocol.Error
	if errors.As(err, &failure) && failure.Code == protocol.CodeNotFound && failure.Source == protocol.SourceEngine {
		return errAbsent
	}
	return err
}

func namespaceRemoval(ctx context.Context, c *protocol.EngineClient, ns string) (string, error) {
	servers, err := c.Servers(ctx, ns)
	if err != nil {
		return "", targetError(err)
	}
	services, err := c.Services(ctx, ns)
	if err != nil {
		return "", targetError(err)
	}
	var losses, names []string
	for _, s := range servers {
		names = append(names, label(s.Name, s.ID))
	}
	if len(names) > 0 {
		losses = append(losses, "servers with their drives: "+strings.Join(names, ", "))
	}
	var zones []string
	order := []protocol.ServiceKind{protocol.ServiceGit, protocol.ServiceS3, protocol.ServiceRegistry, protocol.ServiceOIDC, protocol.ServiceACME}
	slices.SortStableFunc(services, func(a, b protocol.Service) int { return slices.Index(order, a.Kind) - slices.Index(order, b.Kind) })
	for _, s := range services {
		if s.Kind == protocol.ServiceDNS {
			if len(s.Zones) > 1 {
				zones = s.Zones[1:]
			}
			continue
		}
		loss, err := serviceLoss(ctx, c, s)
		if err != nil {
			return "", err
		}
		losses = append(losses, loss)
	}
	if len(zones) > 0 {
		losses = append(losses, "zones with their records: "+strings.Join(zones, ", "))
	}

	records, err := c.Records(ctx, ns)
	names = nil
	for _, r := range records {
		names = append(names, r.Name)
	}
	if err != nil {
		losses = append(losses, "DNS records, not listed because DNS does not answer")
	} else if len(names) > 0 {
		losses = append(losses, "DNS records: "+strings.Join(slices.Compact(names), ", "))
	}

	switches, err := c.VSwitches(ctx, ns)
	names = nil
	for _, v := range switches {
		names = append(names, label(v.Name, v.ID))
	}
	if err != nil {
		losses = append(losses, "vSwitches, not listed because the network could not be read")
	} else if len(names) > 0 {
		losses = append(losses, "vSwitches: "+strings.Join(names, ", "))
	}
	if len(losses) == 0 {
		return "", nil
	}
	return "This removes namespace " + ns + " and everything in it:\n  " + strings.Join(losses, "\n  ") + "\nRemove it all?", nil
}

func serviceLoss(ctx context.Context, c *protocol.EngineClient, s protocol.Service) (string, error) {
	var names []string
	switch s.Kind {
	case protocol.ServiceGit:
		repos, err := c.Repositories(ctx, s.Namespace)
		for _, r := range repos {
			names = append(names, r.Name)
		}
		return listed("Git repositories", names) + " (history and Git keys included)", err
	case protocol.ServiceS3:
		const included = " (locked objects and access keys included)"
		if s.State != protocol.ServiceRunning {
			return "S3 buckets, not listed because S3 is " + string(s.State) + included, nil
		}
		buckets, err := c.Buckets(ctx, s.Namespace)
		if err != nil {
			return "S3 buckets, not listed because S3 does not answer" + included, nil
		}
		for _, b := range buckets {
			names = append(names, b.Name)
		}
		return listed("S3 buckets", names) + included, nil
	case protocol.ServiceRegistry:
		return "registry images and password", nil
	case protocol.ServiceOIDC:
		users, err := c.Users(ctx, s.Namespace)
		for _, u := range users {
			names = append(names, u.Name)
		}
		return listed("OIDC users", names) + " (signing key included)", err
	case protocol.ServiceACME:
		return "ACME CA, key and accounts", nil
	}
	return string(s.Kind) + " and all its data", nil
}

func listed(kind string, names []string) string {
	if len(names) == 0 {
		return kind + ": none listed"
	}
	return kind + ": " + strings.Join(names, ", ")
}
