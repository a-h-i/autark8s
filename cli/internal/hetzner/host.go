// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/openssh"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

type host struct {
	Name, Address, Region string
	ID                    string `yaml:"provider_id"`
}

func (h host) matches(s server) bool {
	if h.ID != "" {
		return h.ID == strconv.Itoa(s.Number)
	}
	return h.Address == s.IP
}

func readHost(path string) (host, error) {
	var h host
	raw, err := os.ReadFile(path)
	if err != nil {
		return h, err
	}
	if yaml.Unmarshal(raw, &h) != nil || h.Name == "" || h.Address == "" {
		return h, fmt.Errorf("invalid host file %s", path)
	}
	return h, nil
}

// printable is text with what a terminal would act on replaced.
func printable(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '?'
	}, text)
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

// listedAt is the address the project records for s, among hosts keyed by address.
func listedAt(s server, servers []server, addresses []string, hosts map[string]host) string {
	if s.IP != "" {
		return s.IP
	}
	for _, address := range addresses {
		h := hosts[address]
		held := slices.ContainsFunc(servers, func(other server) bool { return other.IP == address })
		if strings.HasSuffix(h.Region, ".hetzner") && h.matches(s) && !held {
			return address
		}
	}
	return ""
}

// List compares main addresses, or provider IDs where Robot gives none, including cancelled servers.
func List(ctx context.Context, root string, out io.Writer) error {
	dir := topology.HostsDir(root)
	files, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	hosts := map[string]host{}
	var addresses []string
	for _, file := range files {
		if filepath.Ext(file.Name()) != ".yaml" {
			continue
		}
		h, err := readHost(filepath.Join(dir, file.Name()))
		if err != nil {
			return err
		}
		hosts[h.Address] = h
		addresses = append(addresses, h.Address)
	}
	_, servers, err := inventory(ctx, root)
	if err != nil {
		return err
	}
	for i, s := range servers {
		servers[i] = shown(s)
	}
	robotWidth, hostWidth := 20, 18
	for _, s := range servers {
		robotWidth = max(robotWidth, utf8.RuneCountInString(s.Name))
		hostWidth = max(hostWidth, utf8.RuneCountInString(hosts[s.IP].Name))
	}
	for _, h := range hosts {
		if strings.HasSuffix(h.Region, ".hetzner") {
			hostWidth = max(hostWidth, utf8.RuneCountInString(h.Name))
		}
	}
	row := func(state, ip, number, product, dc, payment, robotName, hostName, system string) {
		fmt.Fprintf(out, "%-10s %-16s %-8s %-16s %-11s %-13s %-*s %-*s %s\n",
			state, ip, number, product, dc, payment, robotWidth, robotName, hostWidth, hostName, system)
	}
	row("STATE", "IP", "NUMBER", "PRODUCT", "DC", "LAST-PAYMENT", "ROBOT-NAME", "HOST-FILE", "SYSTEM")
	for _, s := range servers {
		address := listedAt(s, servers, addresses, hosts)
		h, known := hosts[address]
		state, current := "new", "-"
		if *s.Cancelled {
			state = "cancelled"
		}
		if known {
			state = "known"
		}
		if s.IP == "" {
			current = "not checked"
		} else if !*s.Cancelled {
			if current, err = system(ctx, root, s.IP); err != nil {
				return err
			}
		}
		row(state, cmp.Or(s.IP, "-"), strconv.Itoa(s.Number), s.Product, s.DC, cmp.Or(s.Paid, "-"), cmp.Or(s.Name, "-"), cmp.Or(h.Name, "-"), current)
		delete(hosts, address)
	}
	for _, ip := range addresses {
		if h := hosts[ip]; strings.HasSuffix(h.Region, ".hetzner") {
			row("gone", ip, "-", "-", "-", "-", "-", h.Name, "-")
		}
	}
	return nil
}

// Status resolves a recorded server number before considering the main IP.
func Status(ctx context.Context, root, name string, noSSH bool, out io.Writer) error {
	if filepath.Base(name) != name {
		return fmt.Errorf("unknown host %q", name)
	}
	h, err := readHost(topology.HostFile(root, name))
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
	for _, s := range servers {
		if !h.matches(s) {
			continue
		}
		s = shown(s)
		if s.IP == "" {
			return fmt.Errorf("Robot server %d for %s has no IPv4 address", s.Number, name)
		}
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
	return fmt.Errorf("no matching Robot server for %s", name)
}
