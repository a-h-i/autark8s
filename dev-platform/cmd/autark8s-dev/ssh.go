// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// knownHostsFile holds the server's host key, in the server's folder.
const knownHostsFile = "known_hosts"

// exitStatus is the status of a program the command ran, which the command ends with too.
type exitStatus int

func (s exitStatus) Error() string { return fmt.Sprintf("exit status %d", int(s)) }

// serverSSH is the command that logs in to a server; what follows -- is for ssh to run there.
func (l *commandLine) serverSSH() *cobra.Command {
	var remote []string
	login := func(string, *pflag.FlagSet) request {
		return func(ctx context.Context, client *protocol.EngineClient, names []string) (reply, error) {
			server, err := client.Server(ctx, names[0])
			if err != nil {
				return nil, err
			}
			if err := reachable(ctx, client, server); err != nil {
				return nil, err
			}
			return nil, l.runSSH(ctx, server, remote)
		}
	}
	cmd := l.textLeaf(login, "ssh <name-or-id> [--namespace <name>] [-- <command> ...]", "log in to a server",
		"Log in to a running server as root with your ssh, or run the command after -- there, and exit with its status.\n"+
			"The first login trusts the server's key and remembers it with the server; after that, a key you trust in\n"+
			"your own known_hosts is accepted too.")
	run := cmd.RunE
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if dash := cmd.ArgsLenAtDash(); dash >= 0 {
			args, remote = args[:dash], args[dash:]
		}
		return run(cmd, args)
	}
	return cmd
}

// reachable says why nothing can answer a login, and what to run next.
func reachable(ctx context.Context, client *protocol.EngineClient, s protocol.Server) error {
	switch state := serverStatus(s); state {
	case string(protocol.VMRunning):
	case string(protocol.VMStopped):
		return fmt.Errorf("server %s is stopped: autark8s-dev server start %s", s.ID, s.ID)
	case string(protocol.VMFailed):
		return fmt.Errorf("server %s failed: autark8s-dev server logs %s", s.ID, s.ID)
	case string(protocol.VMStarting):
		return fmt.Errorf("server %s is starting: follow it with autark8s-dev server logs %s -f", s.ID, s.ID)
	case string(protocol.VMStopping):
		return fmt.Errorf("server %s is stopping: once it has stopped, autark8s-dev server start %s", s.ID, s.ID)
	case string(protocol.ServerCreating):
		return fmt.Errorf("server %s is being created. If interrupted: autark8s-dev server start %s", s.ID, s.ID)
	case string(protocol.ServerRemoving):
		return fmt.Errorf("server %s is being removed. If interrupted: autark8s-dev server rm %s", s.ID, s.ID)
	default:
		return fmt.Errorf("server %s is %s: see autark8s-dev server show %s", s.ID, state, s.ID)
	}
	ns, err := client.Namespace(ctx, s.Namespace)
	if err != nil {
		return err
	}
	if namespaceStatus(ns) != "up" {
		return fmt.Errorf("the network of namespace %s is down: autark8s-dev namespace up %s", ns.Name, ns.Name)
	}
	return nil
}

// runSSH runs the caller's ssh in their terminal, with a changed host key always refused.
func (l *commandLine) runSSH(ctx context.Context, server protocol.Server, remote []string) error {
	own := filepath.Join(server.Files, knownHostsFile)
	// ssh splits the option at spaces and expands % in it.
	option := func(path string) string { return `"` + strings.ReplaceAll(path, "%", "%%") + `"` }
	files, checking := option(own), "accept-new"
	if info, err := os.Stat(own); err == nil && info.Size() > 0 {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		files += " " + option(filepath.Join(home, ".ssh", "known_hosts"))
		// Only an empty file is a first login, whatever name the caller's ssh config gives the server.
		checking = "yes"
	}
	args := []string{
		"-o", "StrictHostKeyChecking=" + checking,
		"-o", "GlobalKnownHostsFile=/dev/null",
		"-o", "UpdateHostKeys=no",
		// A shared connection skips the host key check, and addresses are used again.
		"-o", "ControlMaster=no",
		"-o", "ControlPath=none",
		"-o", "UserKnownHostsFile=" + files,
		"root@" + server.Address.String(),
	}
	if len(remote) > 0 {
		args = append(append(args, "--"), remote...)
	}
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	var said lastBytes
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, l.stdout, io.MultiWriter(l.stderr, &said)
	err := cmd.Run()
	var failed *exec.ExitError
	if !errors.As(err, &failed) || failed.ExitCode() < 0 {
		return err
	}
	// Removing the file forgets the key under whatever name ssh stored it; some builds of ssh print a command of their own.
	refused := bytes.Contains(said, []byte("Host key verification failed")) && !bytes.Contains(said, []byte("ssh-keygen "))
	if failed.ExitCode() == 255 && checking == "yes" && refused {
		fmt.Fprintf(l.stderr, "autark8s-dev: if you expect the new key, as after a reinstall, forget the old one with: rm %s\n", shellQuote(own))
	}
	return exitStatus(failed.ExitCode())
}

// lastBytes keeps the end of what is written to it, where ssh says why it failed.
type lastBytes []byte

func (b *lastBytes) Write(p []byte) (int, error) {
	const kept = 4096
	*b = append(*b, p...)
	if len(*b) > kept {
		*b = (*b)[len(*b)-kept:]
	}
	return len(p), nil
}
