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
		check := removalCheck{EngineClient: c, reasons: make(map[string]string)}
		preview := func() (string, error) { return check.question(ctx, noun, ns, args[0]) }
		question, err := preview()
		if errors.Is(err, errAbsent) {
			return send(ctx, c, args)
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
		if !l.accept(ctx) {
			return nil, errors.New("cancelled, nothing removed")
		}
		current, err := preview()
		if errors.Is(err, errAbsent) {
			return send(ctx, c, args)
		}
		if err != nil {
			return nil, err
		}
		if current != question {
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

type removalCheck struct {
	*protocol.EngineClient
	reasons map[string]string
}

func (c removalCheck) question(ctx context.Context, noun, ns, name string) (string, error) {
	switch noun {
	case "server":
		s, err := c.Server(ctx, name)
		if err != nil {
			var failure *protocol.Error
			if errors.As(err, &failure) && failure.Code == protocol.CodeInvalid {
				return "", err
			}
			if absent(err) {
				return "", errAbsent
			}
			return fmt.Sprintf("%s\nCut power to server %s and delete all its drives?", c.unlisted("Server details", err), name), nil
		}
		return fmt.Sprintf("Cut power to %s in %s and delete all its drives?", label(s.Name, s.ID), s.Namespace), nil
	case "repo":
		repos, err := c.Repositories(ctx, ns)
		if err != nil {
			return fmt.Sprintf("%s\nDelete repository %s in %s and its entire history?", c.unlisted("Git repositories", err), name, ns), nil
		}
		if !slices.ContainsFunc(repos, func(r protocol.Repository) bool { return r.Name == name }) {
			return "", errAbsent
		}
		return fmt.Sprintf("Delete repository %s in %s and its entire history?", name, ns), nil
	case "zone":
		zones, err := c.Zones(ctx, ns)
		if err != nil {
			return fmt.Sprintf("%s\nDelete zone %s in %s and all its records?", c.unlisted("Zones", err), name, ns), nil
		}
		for i, zone := range zones {
			if i > 0 && (zone == name || zone == name+"."+zones[0]) {
				return fmt.Sprintf("Delete zone %s and all its records?", zone), nil
			}
		}
		return "", errAbsent
	case "namespace":
		return c.namespaceRemoval(ctx, name)
	case "service":
		kind := protocol.ServiceKind(name)
		if kind == protocol.ServiceDNS || !slices.Contains(protocol.ServiceKinds, kind) {
			return "", nil
		}
		services, err := c.Services(ctx, ns)
		if err != nil {
			loss := c.serviceLoss(ctx, protocol.Service{Namespace: ns, Kind: kind})
			return fmt.Sprintf("%s\nRemove %s in %s?", c.unlisted("Services", err), loss, ns), nil
		}
		for _, s := range services {
			if s.Kind == kind && s.Namespace == ns {
				return fmt.Sprintf("This removes the %s service in %s and everything it holds:\n  %s\nRemove it all?", name, ns, c.serviceLoss(ctx, s)), nil
			}
		}
		return "", errAbsent
	}
	return "", errors.New("unknown removal")
}

var errAbsent = errors.New("nothing removed")

func absent(err error) bool {
	var failure *protocol.Error
	return errors.As(err, &failure) && failure.Code == protocol.CodeNotFound && failure.Source == protocol.SourceEngine
}

func (c removalCheck) namespaceRemoval(ctx context.Context, ns string) (string, error) {
	servers, err := c.Servers(ctx, ns)
	if absent(err) {
		return "", errAbsent
	}
	var losses, names []string
	for _, s := range servers {
		names = append(names, label(s.Name, s.ID))
	}
	if err != nil || len(names) > 0 {
		losses = append(losses, c.listed("servers with their drives", names, err))
	}

	services, err := c.Services(ctx, ns)
	if absent(err) {
		return "", errAbsent
	}
	if err != nil {
		losses = append(losses, c.unlisted("Services and all their data", err))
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
		losses = append(losses, c.serviceLoss(ctx, s))
	}
	if len(zones) > 0 {
		losses = append(losses, "zones with their records: "+strings.Join(zones, ", "))
	}

	records, err := c.Records(ctx, ns)
	names = nil
	for _, r := range records {
		names = append(names, r.Name)
	}
	if err != nil || len(names) > 0 {
		losses = append(losses, c.listed("DNS records", slices.Compact(names), err))
	}

	switches, err := c.VSwitches(ctx, ns)
	names = nil
	for _, v := range switches {
		names = append(names, label(v.Name, v.ID))
	}
	if err != nil || len(names) > 0 {
		losses = append(losses, c.listed("vSwitches", names, err))
	}
	if len(losses) == 0 {
		return "", nil
	}
	return "This removes namespace " + ns + " and everything in it:\n  " + strings.Join(losses, "\n  ") + "\nRemove it all?", nil
}

func (c removalCheck) serviceLoss(ctx context.Context, s protocol.Service) string {
	var names []string
	switch s.Kind {
	case protocol.ServiceGit:
		repos, err := c.Repositories(ctx, s.Namespace)
		for _, r := range repos {
			names = append(names, r.Name)
		}
		return c.listed("Git repositories", names, err) + " (history and Git keys included)"
	case protocol.ServiceS3:
		if s.State != "" && s.State != protocol.ServiceRunning {
			return "S3 buckets, not listed because S3 is " + string(s.State) + " (locked objects and access keys included)"
		}
		buckets, err := c.Buckets(ctx, s.Namespace)
		for _, b := range buckets {
			names = append(names, b.Name)
		}
		return c.listed("S3 buckets", names, err) + " (locked objects and access keys included)"
	case protocol.ServiceRegistry:
		return "registry images and password"
	case protocol.ServiceOIDC:
		users, err := c.Users(ctx, s.Namespace)
		for _, u := range users {
			names = append(names, u.Name)
		}
		return c.listed("OIDC users", names, err) + " (signing key included)"
	case protocol.ServiceACME:
		return "ACME CA, key and accounts"
	}
	return string(s.Kind) + " and all its data"
}

func (c removalCheck) unlisted(kind string, err error) string {
	// A different error for the same unavailable list leaves the removal unchanged.
	if reason, ok := c.reasons[kind]; ok {
		return reason
	}
	reason := err.Error()
	var failure *protocol.Error
	if errors.As(err, &failure) {
		reason = failure.Message
	}
	if i := strings.LastIndex(reason, ": "); i >= 0 {
		reason = reason[i+2:]
	}
	line := kind + ", not listed (" + strings.Join(strings.Fields(reason), " ") + ")"
	c.reasons[kind] = line
	return line
}

func (c removalCheck) listed(kind string, names []string, err error) string {
	if err != nil {
		return c.unlisted(kind, err)
	}
	if len(names) == 0 {
		return kind + ": none listed"
	}
	return kind + ": " + strings.Join(names, ", ")
}
