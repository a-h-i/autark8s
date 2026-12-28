// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

func chooseNamespace(cmd *cobra.Command, client *protocol.EngineClient) error {
	flags := cmd.Flags()
	if flags.Lookup("namespace") == nil || cmd.Name() == "rm" || flags.Changed("namespace") {
		return nil
	}
	if ns := os.Getenv("AUTARK8S_DEV_NAMESPACE"); ns != "" {
		return flags.Set("namespace", ns)
	}
	if cmd.Name() == "ls" {
		switch cmd.Parent().Name() {
		case "service", "server", "vswitch":
			return nil
		}
	}
	if cmd.Parent().Name() == "service" && len(flags.Args()) == 0 {
		return nil
	}
	list, err := client.Namespaces(cmd.Context())
	if err != nil {
		return err
	}
	switch len(list) {
	case 0:
		return wrongUse("create a namespace first with autark8s-dev namespace create <name>")
	case 1:
		return flags.Set("namespace", list[0].Name)
	}
	names := make([]string, len(list))
	for i, n := range list {
		names[i] = n.Name
	}
	return wrongUse("choose a namespace with --namespace: %s", strings.Join(names, ", "))
}

func (l *commandLine) orderServer(ctx context.Context, client *protocol.EngineClient, spec protocol.ServerSpec, pin string, noWait, defaultKeys bool) (reply, error) {
	source := spec.Image
	path, err := imagePath(ctx, source, pin, l.stderr)
	if err != nil {
		return nil, err
	}
	spec.Image = path
	var existing string
	if !spec.Address.IsValid() {
		servers, err := client.Servers(ctx, spec.Namespace)
		if err != nil {
			return nil, err
		}
		for _, s := range servers {
			if s.Name != spec.Name {
				continue
			}
			existing = s.ID
			if s.Image != path {
				reason := "a different image"
				if strings.HasPrefix(source, "https://") && filepath.Dir(s.Image) == filepath.Dir(path) {
					reason = "a different image from the one now at this URL"
				}
				return nil, &protocol.Error{Code: protocol.CodeConflict, Source: protocol.SourceEngine, Message: fmt.Sprintf("server %s (%s) already exists with %s: give --name to make another", s.Name, s.ID, reason)}
			}
		}
	}
	s, err := client.CreateServer(ctx, spec)
	if err != nil {
		return nil, err
	}
	return func(w io.Writer, asJSON bool) error {
		if err := showServers(w, asJSON, s, []protocol.Server{s}); err != nil || asJSON {
			return err
		}
		if existing != "" && existing == s.ID {
			fmt.Fprintf(w, "Server %s already exists. Give --name to make another.\n", s.Name)
		}
		if defaultKeys {
			fmt.Fprintf(w, "SSH keys from ~/.ssh/*.pub: %d\n", len(spec.SSHKeys))
		}
		if noWait {
			return nil
		}
		if err := waitSSH(ctx, net.JoinHostPort(s.Address.String(), "22")); err != nil {
			return fmt.Errorf("SSH did not answer on %s. Server %s remains. See %s", s.Address, s.ID, filepath.Join(s.Files, "console.log"))
		}
		_, err := fmt.Fprintf(w, "ssh root@%s\n", s.Address)
		return err
	}, nil
}

func waitSSH(ctx context.Context, address string) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	dialer := net.Dialer{Timeout: 3 * time.Second}
	for {
		conn, err := dialer.DialContext(ctx, "tcp", address)
		if err == nil {
			_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
			line, err := bufio.NewReader(conn).ReadSlice('\n')
			conn.Close()
			if err == nil && strings.HasPrefix(string(line), "SSH-") {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}
