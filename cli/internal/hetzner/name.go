// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

type identity struct {
	Name, Address, Region string
	ProviderID            yaml.Node `yaml:"provider_id"`
}

func (h identity) number() (int, error) {
	id := h.ProviderID
	if id.Kind == 0 {
		return 0, nil
	}
	n, err := strconv.Atoi(id.Value)
	if id.Kind != yaml.ScalarNode || (id.Tag != "!!int" && id.Tag != "!!str") || err != nil || n <= 0 || strings.HasPrefix(id.Value, "+") {
		return 0, fmt.Errorf("%s: provider_id must be a positive decimal server number", h.Name)
	}
	return n, nil
}

func identities(root string) ([]identity, error) {
	dir := topology.HostsDir(root)
	files, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var hosts []identity
	for _, file := range files {
		if filepath.Ext(file.Name()) != ".yaml" {
			continue
		}
		path := filepath.Join(dir, file.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var h identity
		if yaml.Unmarshal(raw, &h) != nil || h.Region == "" || topology.CheckIPv4(h.Address) != nil || project.CheckHostName(h.Name) != nil {
			return nil, fmt.Errorf("%s: invalid host identity", path)
		}
		if h.Name+".yaml" != file.Name() {
			return nil, fmt.Errorf("%s: host name %q does not match filename", path, h.Name)
		}
		hosts = append(hosts, h)
	}
	return hosts, nil
}

func matchServer(servers []server, address string, id int) (server, error) {
	var byIP, byID server
	for _, s := range servers {
		if s.IP == address {
			if byIP.Number != 0 {
				return server{}, fmt.Errorf("ambiguous address %s", address)
			}
			byIP = s
		}
		if s.Number == id {
			byID = s
		}
	}
	if id != 0 && byIP.Number != byID.Number {
		return server{}, fmt.Errorf("provider_id %d and address %s disagree", id, address)
	}
	if byIP.Number != 0 {
		for _, s := range servers {
			if s.Number == byIP.Number && s.IP != address {
				return server{}, fmt.Errorf("duplicate Robot server number %d", s.Number)
			}
		}
	}
	return byIP, nil
}

var location = regexp.MustCompile(`^[a-z][a-z0-9]*$`)

// Identify fills the Robot metadata of a new host without changing the server.
func Identify(ctx context.Context, root string, h *project.Host) error {
	hosts, err := identities(root)
	if err != nil {
		return err
	}
	for _, existing := range hosts {
		if existing.Address == h.Address {
			return fmt.Errorf("%s already has address %s", existing.Name, h.Address)
		}
	}
	_, servers, err := inventory(ctx, root)
	if err != nil {
		return err
	}
	s, err := matchServer(servers, h.Address, 0)
	if err != nil {
		return err
	}
	if s.Number == 0 {
		return fmt.Errorf("no Robot server at %s", h.Address)
	}
	for _, existing := range hosts {
		if !strings.HasSuffix(existing.Region, ".hetzner") {
			continue
		}
		id, err := existing.number()
		if err != nil {
			return err
		}
		if id == s.Number {
			return fmt.Errorf("%s already has provider_id %d", existing.Name, id)
		}
	}
	dc, _, _ := strings.Cut(strings.ToLower(s.DC), "-")
	if !location.MatchString(dc) {
		return fmt.Errorf("invalid datacenter for Robot server %d", s.Number)
	}
	region := dc + ".hetzner"
	if h.Region != "" && h.Region != region {
		return fmt.Errorf("region %s conflicts with Robot region %s", h.Region, region)
	}
	h.Region = region
	h.ProviderID = s.Number
	return nil
}

type rename struct {
	server server
	name   string
}

// Name previews every change before optionally applying it in filename order.
func Name(ctx context.Context, root string, out io.Writer, apply bool) error {
	hosts, err := identities(root)
	if err != nil {
		return err
	}
	r, servers, err := inventory(ctx, root)
	if err != nil {
		return err
	}
	var changes []rename
	claimed := map[int]string{}
	for _, h := range hosts {
		if !strings.HasSuffix(h.Region, ".hetzner") {
			continue
		}
		id, err := h.number()
		if err != nil {
			return err
		}
		s, err := matchServer(servers, h.Address, id)
		if err != nil {
			return fmt.Errorf("%s: %w", h.Name, err)
		}
		if s.Number == 0 {
			fmt.Fprintf(out, "%s: missing Robot server, skipping\n", h.Name)
			continue
		}
		if other := claimed[s.Number]; other != "" {
			return fmt.Errorf("%s and %s: duplicate target %d", h.Name, other, s.Number)
		}
		claimed[s.Number] = h.Name
		if s.Name != h.Name {
			changes = append(changes, rename{s, h.Name})
		}
	}
	for _, c := range changes {
		fmt.Fprintf(out, "%d %s: %q -> %q\n", c.server.Number, c.server.IP, c.server.Name, c.name)
	}
	if !apply {
		return nil
	}
	for _, c := range changes {
		if err := r.rename(ctx, c.server, c.name); err != nil {
			return fmt.Errorf("failed to confirm rename of %d to %s: %w", c.server.Number, c.name, err)
		}
		fmt.Fprintf(out, "renamed %d to %s\n", c.server.Number, c.name)
	}
	return nil
}
