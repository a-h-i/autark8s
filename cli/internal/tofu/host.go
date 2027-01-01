// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// HostState is what a cluster's state holds on one host.
type HostState struct {
	// Empty is whether the state holds nothing at all, on any host.
	Empty bool
	// Objects is how many managed objects the host's module has.
	Objects int
	// VMs are the VMs the module has, in the state's order.
	VMs []string
	// Disks name the VMs' system and data disks, as DeletedVolume does.
	Disks []string
}

// hostModule is the address of the host's module in a cluster's root.
func hostModule(host string) string { return "module.host[" + strconv.Quote(host) + "]" }

// OnHost reads what the state holds on the host, with tofu state pull, which needs no provider. No error repeats the state.
func (r Root) OnHost(ctx context.Context, host string) (HostState, error) {
	raw, err := r.env.Output(ctx, nil, "tofu", r.args("state", "pull", "-no-color")...)
	if err != nil {
		return HostState{}, fmt.Errorf("reading the state: %w", err)
	}
	all, err := parseState(raw)
	if err != nil {
		return HostState{}, err
	}
	return onHost(all, host), nil
}

// ForgetHost removes the host's module from the state, and nothing at the host.
func (r Root) ForgetHost(ctx context.Context, host string) error {
	out, err := r.Command(ctx, "state", "rm", "-no-color", hostModule(host)).CombinedOutput()
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	}
	return fmt.Errorf("tofu state rm: %w\n%s", err, out)
}

var lastKey = regexp.MustCompile(`\["([^"]+)"\]$`)

func onHost(all []stateResource, host string) HostState {
	s := HostState{Empty: len(all) == 0}
	seen := map[string]bool{}
	for _, res := range all {
		if !res.managed || !strings.HasPrefix(res.address, hostModule(host)+".") {
			continue
		}
		s.Objects += len(res.instances)
		if vm := nodeKey.FindStringSubmatch(res.address); vm != nil && !seen[vm[1]] {
			seen[vm[1]] = true
			s.VMs = append(s.VMs, vm[1])
		}
		parent, name := cutLast(res.address)
		if _, kind := cutLast(parent); kind != "libvirt_volume" {
			continue
		}
		for _, i := range res.instances {
			key := ""
			if m := lastKey.FindStringSubmatch(i); m != nil {
				key = m[1]
			}
			if v := describe(res.address, name, key); !v.ISO {
				s.Disks = append(s.Disks, v.Name)
			}
		}
	}
	return s
}

// cutLast cuts an address at its last dot.
func cutLast(address string) (before, after string) {
	i := strings.LastIndex(address, ".")
	if i < 0 {
		return "", address
	}
	return address[:i], address[i+1:]
}
