// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

var location = regexp.MustCompile(`^[a-z][a-z0-9]*$`)

// Identify fills the Robot metadata of a new host without changing the server; p is the project at root.
func Identify(ctx context.Context, root string, p *model.Project, h *project.Host) error {
	hosts, err := identities(p)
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
	s, err := serverAt(servers, h.Address)
	if err != nil {
		return err
	}
	if s.Number == 0 {
		return fmt.Errorf("no Robot server at %s", h.Address)
	}
	for _, existing := range hosts {
		if existing.onHetzner() && existing.ServerNumber == s.Number {
			return fmt.Errorf("%s already has provider_id %d", existing.Name, s.Number)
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
func Name(ctx context.Context, root string, out, warnings io.Writer, apply bool) error {
	p := model.Open(root)
	hosts, err := identities(p)
	if err != nil {
		return err
	}
	warn(warnings, p)
	r, servers, err := inventory(ctx, root)
	if err != nil {
		return err
	}
	var changes []rename
	claimed := claims{}
	for _, h := range hosts {
		if !h.onHetzner() {
			continue
		}
		s, err := h.match(servers)
		if err != nil {
			return err
		}
		if s.Number == 0 {
			fmt.Fprintf(out, "%s: missing Robot server, skipping\n", h.Name)
			continue
		}
		if err := claimed.add(h.Name, s.Number); err != nil {
			return err
		}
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
