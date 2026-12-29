// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

func chooseNamespace(ctx context.Context, cmd *cobra.Command, client *protocol.EngineClient) error {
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
	list, err := client.Namespaces(ctx)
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

func orderServer(ctx context.Context, client *protocol.EngineClient, spec protocol.ServerSpec, pin string, noWait, defaultKeys bool, progress io.Writer) (reply, error) {
	defaultName := !spec.Address.IsValid() && spec.Name == ""
	if defaultName {
		spec.Name = "server"
	}
	source := spec.Image
	var existing protocol.Server
	servers, err := client.Servers(ctx, spec.Namespace)
	if err != nil {
		return nil, err
	}
	for _, held := range servers {
		if (spec.Name != "" && held.Name == spec.Name) || (spec.Name == "" && held.Address == spec.Address) {
			existing = held
			break
		}
	}
	var files []string
	if defaultKeys {
		if existing.ID != "" {
			spec.SSHKeys = existing.SSHKeys
		} else {
			home, err := os.UserHomeDir()
			if err != nil {
				return nil, err
			}
			files, err = filepath.Glob(filepath.Join(home, ".ssh", "*.pub"))
			if err != nil {
				return nil, err
			}
			files = slices.DeleteFunc(files, func(path string) bool { return strings.HasSuffix(path, "-cert.pub") })
			if err := readKeys(&spec, files); err != nil {
				return nil, err
			}
		}
	}
	path, err := imagePath(ctx, source, pin, progress)
	if err != nil {
		return nil, err
	}
	spec.Image = path
	if existing.ID != "" && existing.Image != path && !spec.Address.IsValid() {
		reason := "a different image"
		if strings.HasPrefix(source, "https://") && filepath.Dir(existing.Image) == filepath.Dir(path) {
			reason = "a different image from the one now at this URL"
		}
		return nil, &protocol.Error{Code: protocol.CodeConflict, Source: protocol.SourceEngine, Message: fmt.Sprintf("%s already exists with %s: give --name to make another", existing.ID, reason)}
	}
	s, err := client.CreateServer(ctx, spec)
	if err != nil {
		var refusal *protocol.Error
		if defaultName && existing.ID != "" && errors.As(err, &refusal) && refusal.Code == protocol.CodeConflict && differentHardware(spec.Description, existing.Hardware) {
			refusal.Message = fmt.Sprintf("%s already exists with different hardware: give --name to make another", existing.ID)
		}
		return nil, err
	}
	return func(w io.Writer, asJSON bool) error {
		if err := showServers(w, asJSON, s, []protocol.Server{s}); err != nil || asJSON {
			return err
		}
		if existing.ID == s.ID {
			fmt.Fprintf(w, "%s already exists and is running.", s.ID)
			if !spec.Address.IsValid() {
				fmt.Fprint(w, " Give --name to make another.")
			}
			fmt.Fprintln(w)
		} else {
			for _, file := range files {
				fmt.Fprintf(w, "SSH key: ~/.ssh/%s\n", filepath.Base(file))
			}
			warnKnownHost(ctx, progress, s.Address.String())
		}
		if noWait {
			return nil
		}
		fmt.Fprintf(progress, "Waiting for SSH on %s, up to 4 minutes...\n", s.Address)
		if err := waitSSH(ctx, net.JoinHostPort(s.Address.String(), "22")); err != nil {
			return fmt.Errorf("SSH did not answer on %s. Server %s remains. See autark8s-dev server console %s. For an image without SSH, use --no-wait", s.Address, s.ID, s.ID)
		}
		_, err := fmt.Fprintf(w, "ssh root@%s\n", s.Address)
		return err
	}, nil
}

func differentHardware(raw json.RawMessage, held protocol.Hardware) bool {
	var d description
	if json.Unmarshal(raw, &d) != nil {
		return false
	}
	if d.CPU != held.CPU || d.Memory*1024 != float64(held.MemoryMiB) || len(d.Drives) != len(held.Drives) {
		return true
	}
	for i, drive := range d.Drives {
		if drive.Type != held.Drives[i].Type || drive.CapacityGiB != float64(held.Drives[i].CapacityGiB) {
			return true
		}
	}
	return false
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

func warnKnownHost(ctx context.Context, w io.Writer, address string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	file := filepath.Join(home, ".ssh", "known_hosts")
	if exec.CommandContext(ctx, "ssh-keygen", "-F", address, "-f", file).Run() == nil {
		fmt.Fprintf(w, "SSH already knows %s. If the key belongs to a previous server, remove it with ssh-keygen -R %s\n", address, address)
	}
}
