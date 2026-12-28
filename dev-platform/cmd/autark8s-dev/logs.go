// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode"

	"github.com/spf13/pflag"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// logCommand reads the caller's logs without keeping an engine request open while following.
func (l *commandLine) logCommand(command string, flags *pflag.FlagSet) request {
	follow := flags.BoolP("follow", "f", false, "keep printing new output until Ctrl+C")
	var namespace string
	if command == "logs" {
		flags.StringVar(&namespace, "namespace", "", "the namespace the service is in")
	}
	return func(ctx context.Context, client *protocol.EngineClient, names []string) (reply, error) {
		if len(names) != 1 {
			return nil, errUsage
		}
		if command == "logs" {
			if namespace == "" {
				return nil, wrongUse("service logs needs --namespace")
			}
			service, err := client.Service(ctx, namespace, protocol.ServiceKind(names[0]))
			if err != nil {
				return nil, err
			}
			return nil, printJournal(ctx, l.stdout, service.Unit, *follow)
		}
		server, err := client.Server(ctx, names[0])
		if err != nil {
			return nil, err
		}
		if server.VM == protocol.VMFailed {
			fmt.Fprintf(l.stdout, "Server %s failed. Its journal follows.\n", server.ID)
			if err := printJournal(ctx, l.stdout, server.Unit, false); err != nil {
				if ctx.Err() != nil {
					return nil, err
				}
				fmt.Fprintf(l.stderr, "autark8s-dev: %v\n", err)
			}
			fmt.Fprintln(l.stdout, "Serial console (may include earlier boots)")
		}
		path := filepath.Join(server.Files, protocol.ConsoleFile)
		_, err = os.Stat(path)
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("server %s has no console log yet", server.ID)
		}
		if err != nil {
			return nil, err
		}
		// Some versions of tail stop at EOF when following a regular file on standard input.
		cmd := exec.CommandContext(ctx, "tail", "-n", "100", path)
		return nil, printLog(cmd, l.stdout, *follow)
	}
}

// printJournal reads one unit from the caller's user journal.
func printJournal(ctx context.Context, out io.Writer, unit string, follow bool) error {
	if unit == "" {
		return fmt.Errorf("the engine gave no unit for the journal")
	}
	return printLog(exec.CommandContext(ctx, "journalctl", "--user", "--user-unit="+unit, "--no-pager", "-n", "100"), out, follow)
}

func logRune(ch rune) rune {
	if unicode.IsPrint(ch) || ch == '\n' || ch == '\t' {
		return ch
	}
	return -1
}

// printLog drops terminal controls and flushes even a prompt without a newline.
func printLog(cmd *exec.Cmd, out io.Writer, follow bool) error {
	if follow {
		cmd.Args = slices.Insert(cmd.Args, 1, "-f")
	}
	// Only the command receives the terminal interrupt, so it can report the signal before its child exits.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	r := bufio.NewReader(pipe)
	w := bufio.NewWriter(out)
	for {
		ch, _, err := r.ReadRune()
		if err == io.EOF {
			break
		}
		if err == nil && logRune(ch) >= 0 {
			_, err = w.WriteRune(ch)
		}
		if err == nil && r.Buffered() == 0 {
			err = w.Flush()
		}
		if err != nil {
			_ = cmd.Cancel()
			_ = cmd.Wait()
			return err
		}
	}
	if err := cmd.Wait(); err != nil {
		if reason := strings.TrimSpace(strings.Map(logRune, stderr.String())); reason != "" {
			return fmt.Errorf("reading the log with %s: %s", cmd.Args[0], reason)
		}
		return fmt.Errorf("reading the log with %s: %w", cmd.Args[0], err)
	}
	return nil
}
