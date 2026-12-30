// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"errors"
	"fmt"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// identity is what a host file says about which Robot server the host is.
type identity topology.Host

func (h identity) onHetzner() bool { return topology.Host(h).AtHetzner() }

// readIdentity reads the project host's identity; only a host at Hetzner needs its provider_id to be a server number.
func readIdentity(p *model.Project, host string) (identity, error) {
	h, err := p.Host(host)
	if err != nil {
		return identity{}, err
	}
	stated, err := h.Read(identityFields...)
	return identity(stated), err
}

var identityFields = []string{"region", "address", "provider_id"}

// hostFile is one of the project's host files: its identity, or why it has none.
type hostFile struct {
	name string
	identity
	err error
}

func hostFiles(p *model.Project) ([]hostFile, error) {
	names, err := p.Hosts()
	if err != nil {
		return nil, err
	}
	files := make([]hostFile, 0, len(names))
	for _, name := range names {
		h, err := readIdentity(p, name)
		if err != nil {
			err = errors.New(printable.Lines(err.Error()))
		}
		files = append(files, hostFile{name, h, err})
	}
	return files, nil
}

// identities refuses the project when one of its host files is refused.
func identities(p *model.Project) ([]identity, error) {
	files, err := hostFiles(p)
	if err != nil {
		return nil, err
	}
	hosts := make([]identity, 0, len(files))
	for _, f := range files {
		if f.err != nil {
			return nil, f.err
		}
		hosts = append(hosts, f.identity)
	}
	return hosts, nil
}

var errNoIPv4 = errors.New("has no IPv4 address")

// is says whether s is the host's server. A recorded number must agree with the address; only at Hetzner does it point to a server by itself.
func (h identity) is(s server) (bool, error) {
	byAddress, byNumber := h.Address == s.IP, h.ServerNumber != 0 && h.ServerNumber == s.Number
	switch {
	case byAddress && (byNumber || h.ServerNumber == 0):
		return true, nil
	case !byAddress && !(byNumber && h.onHetzner()):
		return false, nil
	case s.IP == "":
		return false, fmt.Errorf("Robot server %d for %s %w", s.Number, h.Name, errNoIPv4)
	}
	return false, fmt.Errorf("%s: provider_id and Robot address disagree: %d at %s does not match Robot server %d at %s", h.Name, h.ServerNumber, h.Address, s.Number, s.IP)
}

// match finds the host's server, or the zero server when Robot has none; with errNoIPv4 it gives the server too.
func (h identity) match(servers []server) (server, error) {
	addressed, err := serverAt(servers, h.Address)
	if err != nil {
		return server{}, fmt.Errorf("%s: %w", h.Name, err)
	}
	var numbered server
	for _, s := range servers {
		if h.ServerNumber == 0 || h.ServerNumber != s.Number || !h.onHetzner() {
			continue
		}
		if numbered.Number != 0 {
			return server{}, fmt.Errorf("%s: duplicate Robot server number %d", h.Name, s.Number)
		}
		numbered = s
	}
	_, numberErr := h.is(numbered)
	if addressed.Number == 0 {
		if errors.Is(numberErr, errNoIPv4) {
			return numbered, numberErr
		}
		return server{}, numberErr
	}
	if _, err := h.is(addressed); err != nil {
		if errors.Is(numberErr, errNoIPv4) {
			return server{}, fmt.Errorf("%w. %v", err, numberErr)
		}
		return server{}, err
	}
	return addressed, nil
}

// serverAt finds the one server with the main address, or the zero server.
func serverAt(servers []server, address string) (server, error) {
	var found server
	for _, s := range servers {
		if s.IP != address {
			continue
		}
		if found.Number != 0 {
			return server{}, fmt.Errorf("ambiguous address %s", address)
		}
		found = s
	}
	for _, s := range servers {
		if found.Number != 0 && s.Number == found.Number && s.IP != address {
			return server{}, fmt.Errorf("duplicate Robot server number %d", s.Number)
		}
	}
	return found, nil
}

// claims is the project host of each Robot server, by the server's number.
type claims map[int]string

func (c claims) add(host string, number int) error {
	if other := c[number]; other != "" {
		return fmt.Errorf("multiple project hosts claim Robot server %d: %s and %s", number, other, host)
	}
	c[number] = host
	return nil
}
