// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/a-h-i/autark8s/cli/internal/openssh"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// printable is text with what a terminal would act on replaced.
func printable(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '?'
	}, text)
}

// printableLines is printable text that keeps its line breaks.
func printableLines(text string) string {
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = printable(lines[i])
	}
	return strings.Join(lines, "\n")
}

// shown is s with its text made printable.
func shown(s server) server {
	for _, text := range []*string{&s.Name, &s.Product, &s.DC, &s.Status, &s.Paid} {
		*text = printable(*text)
	}
	return s
}

func system(ctx context.Context, root, ip string) (string, error) {
	args := openssh.Options("-o", "StrictHostKeyChecking=yes", "-o", "BatchMode=yes", "-o", "UpdateHostKeys=no", "-o", "ConnectTimeout=5", "-n", "root@"+ip, "hostname")
	out, err := tool.Plain(root).Output(ctx, nil, "ssh", args...)
	switch {
	case err != nil && ctx.Err() != nil:
		return "", ctx.Err()
	case err != nil:
		return "unreachable", nil
	case strings.TrimSpace(string(out)) == "rescue":
		return "rescue", nil
	}
	return "installed", nil
}

type listRow struct {
	state, host, ip string
	server          server // the zero server for a host without one
}

// compare gives a row for each server, then one for each host that has none, and says what is wrong with each broken one.
func compare(files []hostFile, servers []server) ([]listRow, []error) {
	known := claims{}
	var unmatched []listRow
	var problems []error
	for _, f := range files {
		s, err := server{}, f.err
		if err == nil {
			s, err = f.match(servers)
		}
		if err == nil && s.Number != 0 || errors.Is(err, errNoIPv4) {
			err = known.add(f.name, s.Number)
		}
		switch {
		case err != nil:
			unmatched = append(unmatched, listRow{state: "broken", host: f.name, ip: f.Address})
			problems = append(problems, err)
		case s.Number == 0 && f.onHetzner():
			unmatched = append(unmatched, listRow{state: "gone", host: f.name, ip: f.Address})
		}
	}
	rows := make([]listRow, 0, len(servers)+len(unmatched))
	for _, s := range servers {
		row := listRow{state: "new", host: known[s.Number], ip: s.IP, server: s}
		if *s.Cancelled {
			row.state = "cancelled"
		}
		if row.host != "" {
			row.state = "known"
		}
		rows = append(rows, row)
	}
	return append(rows, unmatched...), problems
}

// List compares project hosts with Robot, including cancelled servers; a broken host is a row, not an error.
func List(ctx context.Context, root string, out io.Writer) error {
	files, err := hostFiles(root)
	if err != nil {
		return err
	}
	_, servers, err := inventory(ctx, root)
	if err != nil {
		return err
	}
	rows, problems := compare(files, servers)
	robotWidth, hostWidth := 20, 18
	for i := range rows {
		rows[i].server, rows[i].host = shown(rows[i].server), printable(rows[i].host)
		robotWidth = max(robotWidth, utf8.RuneCountInString(rows[i].server.Name))
		hostWidth = max(hostWidth, utf8.RuneCountInString(rows[i].host))
	}
	line := func(state, ip, number, product, dc, payment, robotName, hostName, system string) {
		fmt.Fprintf(out, "%-10s %-16s %-8s %-16s %-11s %-13s %-*s %-*s %s\n",
			state, ip, number, product, dc, payment, robotWidth, robotName, hostWidth, hostName, system)
	}
	line("STATE", "IP", "NUMBER", "PRODUCT", "DC", "LAST-PAYMENT", "ROBOT-NAME", "HOST-FILE", "SYSTEM")
	for _, row := range rows {
		s := row.server
		if s.Number == 0 {
			line(row.state, cmp.Or(row.ip, "-"), "-", "-", "-", "-", "-", row.host, "-")
			continue
		}
		current := "-"
		if s.IP == "" {
			current = "not checked"
		} else if !*s.Cancelled {
			if current, err = system(ctx, root, s.IP); err != nil {
				return err
			}
		}
		line(row.state, cmp.Or(s.IP, "-"), strconv.Itoa(s.Number), s.Product, s.DC, cmp.Or(s.Paid, "-"), cmp.Or(s.Name, "-"), cmp.Or(row.host, "-"), current)
	}
	if len(problems) > 0 {
		fmt.Fprintf(out, "\nBroken hosts:\n%v\n", errors.Join(problems...))
	}
	return nil
}

// Status shows the Robot server of one project host.
func Status(ctx context.Context, root, name string, noSSH bool, out io.Writer) error {
	if !topology.IsName(name) {
		return fmt.Errorf("unknown host %q", name)
	}
	h, err := readIdentity(root, name)
	if os.IsNotExist(err) {
		return fmt.Errorf("no host file named %s", name)
	}
	if err != nil {
		return err
	}
	r, servers, err := inventory(ctx, root)
	if err != nil {
		return err
	}
	s, err := h.match(servers)
	if err != nil {
		return err
	}
	if s.Number == 0 {
		return fmt.Errorf("no matching Robot server for %s", name)
	}
	s = shown(s)
	rescue, err := r.rescue(ctx, s.Number)
	if err != nil {
		return err
	}
	current := "not checked"
	if !noSSH {
		if current, err = system(ctx, root, s.IP); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(out, `HOST          %s
SERVER        %d (%s, %s)
ROBOT NAME    %s
ADDRESS       %s
STATUS        %s
CANCELLED     %t
LAST PAYMENT  %s
RESCUE        %s
SYSTEM        %s
`, name, s.Number, s.Product, s.DC, cmp.Or(s.Name, "-"), s.IP, s.Status, *s.Cancelled, cmp.Or(s.Paid, "-"), rescue, current)
	return err
}
