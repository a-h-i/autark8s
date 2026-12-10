// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package netd

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// fakeSystem is a workstation in memory: it holds what the daemon made and what the test put there.
type fakeSystem struct {
	links      map[string]*Link
	routes     []Route
	portVLANs  map[string][]int
	forwarding bool
	firewall   string
	trusted    map[string]bool
	masquerade map[string][]netip.Prefix
	guarded    map[string]string
	docker     map[string]bool
	routing    map[string]DomainRouting
}

func newFakeSystem() *fakeSystem {
	return &fakeSystem{
		links:      map[string]*Link{},
		forwarding: true,
		routes:     []Route{{Dst: netip.MustParsePrefix("0.0.0.0/0"), Dev: "eth0"}, {Dst: netip.MustParsePrefix("192.168.1.0/24"), Dev: "eth0"}},
		portVLANs:  map[string][]int{},
		trusted:    map[string]bool{},
		masquerade: map[string][]netip.Prefix{},
		guarded:    map[string]string{},
		docker:     map[string]bool{},
		routing:    map[string]DomainRouting{},
	}
}

func (f *fakeSystem) Links(context.Context) ([]Link, error) {
	names := make([]string, 0, len(f.links))
	for name := range f.links {
		names = append(names, name)
	}
	slices.Sort(names)
	links := make([]Link, len(names))
	for i, name := range names {
		links[i] = *f.links[name]
	}
	return links, nil
}

func (f *fakeSystem) Routes(context.Context) ([]Route, error) { return f.routes, nil }

func (f *fakeSystem) add(link Link) error {
	if _, exists := f.links[link.Name]; exists {
		return fmt.Errorf("RTNETLINK answers: File exists: %s", link.Name)
	}
	f.links[link.Name] = &link
	return nil
}

func (f *fakeSystem) AddBridge(_ context.Context, name, alias string) error {
	return f.add(Link{Name: name, Kind: "bridge", Alias: alias, VLANFiltering: true})
}

func (f *fakeSystem) AddTap(_ context.Context, name, alias string, _ uint32, bridge string) error {
	return f.add(Link{Name: name, Kind: "tun", Alias: alias, Master: bridge})
}

func (f *fakeSystem) AddVLAN(_ context.Context, name, alias, bridge string, vlan int) error {
	return f.add(Link{Name: name, Kind: "vlan", Alias: alias, Parent: bridge, VLAN: vlan})
}

func (f *fakeSystem) AddAddress(_ context.Context, link string, address netip.Prefix) error {
	f.links[link].Addresses = append(f.links[link].Addresses, address)
	f.routes = append(f.routes, Route{Dst: address.Masked(), Dev: link})
	return nil
}

func (f *fakeSystem) DeleteLink(_ context.Context, name string) error {
	if _, exists := f.links[name]; !exists {
		return fmt.Errorf("Cannot find device %q", name)
	}
	delete(f.links, name)
	delete(f.routing, name)
	f.routes = slices.DeleteFunc(f.routes, func(r Route) bool { return r.Dev == name })
	return nil
}

func (f *fakeSystem) AddPortVLAN(_ context.Context, port string, vlan int) error {
	if !slices.Contains(f.portVLANs[port], vlan) {
		f.portVLANs[port] = append(f.portVLANs[port], vlan)
	}
	return nil
}

func (f *fakeSystem) DeletePortVLAN(_ context.Context, port string, vlan int) error {
	f.portVLANs[port] = slices.DeleteFunc(f.portVLANs[port], func(v int) bool { return v == vlan })
	return nil
}

func (f *fakeSystem) Forwarding(context.Context) (bool, error) { return f.forwarding, nil }

func (f *fakeSystem) UnsupportedFirewall(context.Context) (string, error) { return f.firewall, nil }

func (f *fakeSystem) TrustInterface(_ context.Context, name string) error {
	f.trusted[name] = true
	return nil
}

func (f *fakeSystem) UntrustNetwork(_ context.Context, bridge string) error {
	for name := range f.trusted {
		if name == bridge || strings.HasPrefix(name, bridge+".") {
			delete(f.trusted, name)
		}
	}
	return nil
}

func (f *fakeSystem) SetNetworkRules(_ context.Context, table, bridge string, sources []netip.Prefix) error {
	f.masquerade[table] = sources
	f.guarded[table] = bridge
	return nil
}

func (f *fakeSystem) DeleteNetworkRules(_ context.Context, table string) error {
	delete(f.masquerade, table)
	delete(f.guarded, table)
	return nil
}

func (f *fakeSystem) AllowDockerForward(_ context.Context, bridge string) error {
	f.docker[bridge] = true
	return nil
}

func (f *fakeSystem) DisallowDockerForward(_ context.Context, bridge string) error {
	delete(f.docker, bridge)
	return nil
}

func (f *fakeSystem) DomainRouting(_ context.Context, link string) (DomainRouting, error) {
	return f.routing[link], nil
}

func (f *fakeSystem) SetDomainRouting(_ context.Context, link string, resolver netip.AddrPort, domains []string) error {
	f.routing[link] = DomainRouting{Resolvers: []netip.AddrPort{resolver}, Domains: domains}
	return nil
}
