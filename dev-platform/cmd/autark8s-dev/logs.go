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
		var cmd *exec.Cmd
		if command == "logs" {
			if namespace == "" {
				return nil, wrongUse("service logs needs --namespace")
			}
			service, err := client.Service(ctx, namespace, protocol.ServiceKind(names[0]))
			if err != nil {
				return nil, err
			}
			if service.Unit == "" {
				return nil, fmt.Errorf("the engine gave no unit for %s", names[0])
			}
			cmd = exec.CommandContext(ctx, "journalctl", "--user", "--user-unit="+service.Unit, "--no-pager", "-n", "100")
		} else {
			server, err := client.Server(ctx, names[0])
			if err != nil {
				return nil, err
			}
			file, err := openConsole(server)
			if err != nil {
				return nil, err
			}
			defer file.Close()
			cmd = exec.CommandContext(ctx, "tail", "-n", "100")
			cmd.Stdin = file
		}
		if *follow {
			cmd.Args = append(cmd.Args, "-f")
		}
		return nil, printLog(cmd, l.stdout)
	}
}

// openConsole pins a regular file owned by the caller, including while tail follows it.
func openConsole(server protocol.Server) (*os.File, error) {
	if !filepath.IsAbs(server.Files) {
		return nil, fmt.Errorf("the engine gave no folder for server %s", server.ID)
	}
	f, err := os.OpenFile(filepath.Join(server.Files, "console.log"), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if os.IsNotExist(err) {
		return nil, fmt.Errorf("server %s has no console log yet", server.ID)
	}
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
		f.Close()
		return nil, fmt.Errorf("server %s's console must be a regular file you own", server.ID)
	}
	return f, nil
}

// printLog drops terminal controls and flushes even a prompt without a newline.
func printLog(cmd *exec.Cmd, out io.Writer) error {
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
		if err == nil && (unicode.IsPrint(ch) || ch == '\n' || ch == '\t') {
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
		return fmt.Errorf("reading the log with %s: %w", cmd.Args[0], err)
	}
	return nil
}
