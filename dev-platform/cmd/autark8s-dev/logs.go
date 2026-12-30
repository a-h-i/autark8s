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

// serviceLogs reads a service's journal without keeping an engine request open while following.
func (l *commandLine) serviceLogs(_ string, flags *pflag.FlagSet) request {
	follow := followFlag(flags)
	namespace := flags.StringP("namespace", "n", "", "the namespace the service is in")
	return func(ctx context.Context, client *protocol.EngineClient, names []string) (reply, error) {
		if len(names) != 1 {
			return nil, errUsage
		}
		if *namespace == "" {
			return nil, wrongUse("service logs needs --namespace")
		}
		service, err := client.Service(ctx, *namespace, protocol.ServiceKind(names[0]))
		if err != nil {
			return nil, err
		}
		return nil, printJournal(ctx, l.stdout, service.Unit, *follow)
	}
}

// serverLogs reads a server's serial console without keeping an engine request open while following.
func (l *commandLine) serverLogs(_ string, flags *pflag.FlagSet) request {
	follow := followFlag(flags)
	return func(ctx context.Context, client *protocol.EngineClient, names []string) (reply, error) {
		if len(names) != 1 {
			return nil, errUsage
		}
		server, err := client.Server(ctx, names[0])
		if err != nil {
			return nil, err
		}
		failure := ""
		if server.VM == protocol.VMFailed {
			failure = "failed"
		}
		if server.VM == protocol.VMStopped {
			failed, err := lastRunFailed(ctx, server.Unit)
			if err != nil {
				fmt.Fprintf(l.stderr, "autark8s-dev: %v\n", err)
			}
			if failed {
				failure = "is stopped, and its last run failed"
			}
		}
		if failure != "" {
			fmt.Fprintf(l.stdout, "Server %s %s. Its journal follows.\n", server.ID, failure)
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
		out := &lineTracker{out: l.stdout}
		if err := printLog(cmd, out, *follow); err != nil {
			return nil, err
		}
		if !*follow && serverStatus(server) == string(protocol.VMRunning) {
			if out.midLine {
				fmt.Fprintln(l.stderr)
			}
			fmt.Fprintf(l.stderr, "This is the server's output, read-only. Log in with %s; journalctl there shows the system's own log.\n", sshCommand(server))
		}
		return nil, nil
	}
}

func followFlag(flags *pflag.FlagSet) *bool {
	return flags.BoolP("follow", "f", false, "keep printing new output until Ctrl+C")
}

// lineTracker records whether what was written ends inside a line.
type lineTracker struct {
	out     io.Writer
	midLine bool
}

func (t *lineTracker) Write(p []byte) (int, error) {
	if len(p) > 0 {
		t.midLine = p[len(p)-1] != '\n'
	}
	return t.out.Write(p)
}

// unitFields are those --user-unit matches, and the identifier, which a line keeps when its process ended before the journal read it.
var unitFields = []string{"_SYSTEMD_USER_UNIT", "USER_UNIT", "COREDUMP_USER_UNIT", "OBJECT_SYSTEMD_USER_UNIT", "SYSLOG_IDENTIFIER"}

// printJournal reads one unit from the caller's user journal.
func printJournal(ctx context.Context, out io.Writer, unit string, follow bool) error {
	if unit == "" {
		return fmt.Errorf("the engine gave no unit for the journal")
	}
	args := []string{"--user", "--no-pager", "-n", "100"}
	for _, field := range unitFields {
		args = append(args, field+"="+unit, "+")
	}
	return printLog(exec.CommandContext(ctx, "journalctl", args[:len(args)-1]...), out, follow)
}

// The IDs of systemd's messages about a unit, from its sd-messages.h.
const (
	unitStarting = "7d4958e842da4a758f6c1cdc7b36dcc5"
	unitStopping = "de5b426a63be47a7b6ac3eaac82e2f6f"
	unitFailed   = "d9b373ed55a64feb8242e02dbe79a49c"
)

// lastRunFailed says whether a unit's last run failed by itself: systemd also says that a unit failed after it stopped one by cutting its power.
func lastRunFailed(ctx context.Context, unit string) (bool, error) {
	var events strings.Builder
	cmd := exec.CommandContext(ctx, "journalctl", "--user", "--quiet", "--no-pager", "--output=cat", "--output-fields=MESSAGE_ID", "-n", "2",
		"USER_UNIT="+unit, "MESSAGE_ID="+unitStarting, "MESSAGE_ID="+unitStopping, "MESSAGE_ID="+unitFailed)
	if err := printLog(cmd, &events, false); err != nil {
		return false, err
	}
	last := strings.Fields(events.String())
	return len(last) > 0 && last[len(last)-1] == unitFailed && last[0] != unitStopping, nil
}

func logRune(ch rune) rune {
	if unicode.IsPrint(ch) || ch == '\n' || ch == '\t' {
		return ch
	}
	return -1
}

// sequenceState is where a stream stands in a terminal control sequence.
type sequenceState int

const (
	inText sequenceState = iota
	afterEscape
	atControlSequence // just after ESC [
	inSequence
	inControlString
)

// sequenceFilter removes terminal control sequences from a stream; none lasts past its line, so any line may start the stream.
type sequenceFilter struct {
	state sequenceState
	final rune // the lowest rune that ends the sequence
}

// text is what to print for the stream's next rune, which is never a terminal control.
func (f *sequenceFilter) text(ch rune) string {
	// A C1 control is one rune for ESC and another.
	if ch >= 0x80 && ch <= 0x9f {
		f.state, ch = afterEscape, ch-0x40
	}
	switch {
	case ch == '\n':
		f.state = inText
	case ch == 0x1b:
		f.state = afterEscape
		return ""
	case ch == 0x18 || ch == 0x1a: // CAN and SUB cancel a sequence
		f.state = inText
		return ""
	case f.state == inControlString:
		if ch == '\a' {
			f.state = inText
		}
		return ""
	case ch < ' ' || ch > '~': // no part of a sequence
	case f.state == afterEscape:
		switch {
		case ch == '[':
			f.state, f.final = atControlSequence, '@'
		case strings.ContainsRune("]PX^_", ch):
			f.state = inControlString
		case ch < '0':
			f.state, f.final = inSequence, '0'
		default:
			f.state = inText
		}
		return ""
	// Another writer's line, such as a kernel timestamp, can cut into a sequence: its bracket is text.
	case f.state == atControlSequence && ch == ' ':
		f.state = inText
		return "[ "
	case f.state != inText && ch != '[':
		f.state = inSequence
		if ch >= f.final {
			f.state = inText
		}
		return ""
	}
	if logRune(ch) < 0 {
		return ""
	}
	f.state = inText
	return string(ch)
}

// printLog drops terminal control sequences and flushes even a prompt without a newline.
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
	var filter sequenceFilter
	for {
		ch, _, err := r.ReadRune()
		if err == io.EOF {
			break
		}
		if err == nil {
			_, err = w.WriteString(filter.text(ch))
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
