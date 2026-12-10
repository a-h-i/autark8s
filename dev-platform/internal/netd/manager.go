// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package netd

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"sync"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// Manager carries out the six requests on a System, one at a time. It keeps nothing: what exists is read from the System.
type Manager struct {
	mu  sync.Mutex
	sys System
}

// NewManager returns a Manager of a System.
func NewManager(sys System) *Manager {
	return &Manager{sys: sys}
}

// CreateNetwork makes network's bridge with its gateways, or completes one it made before.
func (m *Manager) CreateNetwork(ctx context.Context, network int, spec protocol.NetworkSpec) (protocol.Network, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var none protocol.Network
	if err := checkNetworkID(network); err != nil {
		return none, err
	}
	if err := checkGateways(spec.Gateways); err != nil {
		return none, err
	}
	firewall, err := m.sys.UnsupportedFirewall(ctx)
	if err != nil {
		return none, err
	}
	if firewall != "" {
		return none, fail(protocol.CodeUnsupported, "this workstation's firewall is %s, which the daemon does not handle", firewall)
	}
	forwarding, err := m.sys.Forwarding(ctx)
	if err != nil {
		return none, err
	}
	if !forwarding {
		return none, fail(protocol.CodeUnsupported, "this workstation does not forward IPv4; as root, run: sysctl -w net.ipv4.ip_forward=1")
	}
	links, err := m.sys.Links(ctx)
	if err != nil {
		return none, err
	}
	name := bridgeName(network)
	bridge, exists := findLink(links, name)
	if exists && !isOwnBridge(bridge) {
		return none, fail(protocol.CodeConflict, "an interface %s exists that this daemon did not make", name)
	}
	missing, perr := m.missingGateways(ctx, bridge, spec.Gateways)
	if perr != nil {
		return none, perr
	}
	if !exists {
		if err := m.sys.AddBridge(ctx, name, networkAlias); err != nil {
			return none, err
		}
	}
	for _, gateway := range missing {
		if err := m.sys.AddAddress(ctx, name, gateway); err != nil {
			return none, err
		}
	}
	if err := m.sys.AllowDockerForward(ctx, name); err != nil {
		return none, err
	}
	if err := m.secure(ctx, network); err != nil {
		return none, err
	}
	return protocol.Network{ID: network, Name: name, Gateways: spec.Gateways}, nil
}

// CreateUplink makes a host's tap on network's bridge, owned by uid.
func (m *Manager) CreateUplink(ctx context.Context, network, host int, uid uint32) (protocol.Uplink, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var none protocol.Uplink
	if err := checkHostID(host); err != nil {
		return none, err
	}
	links, bridge, err := m.ownNetwork(ctx, network)
	if err != nil {
		return none, err
	}
	name := tapName(network, host)
	uplink := protocol.Uplink{Network: network, Host: host, Name: name, UID: uid}
	tap, exists := findLink(links, name)
	if !exists {
		return uplink, m.sys.AddTap(ctx, name, uplinkAlias(uid), uid, bridge.Name)
	}
	if !isOwnUplink(tap, bridge.Name) {
		return none, fail(protocol.CodeConflict, "an interface %s exists that this daemon did not make", name)
	}
	if tap.Alias != uplinkAlias(uid) {
		return none, fail(protocol.CodeConflict, "the uplink %s belongs to another user", name)
	}
	return uplink, nil
}

// CreateVSwitch makes a VLAN interface of network's bridge with each subnet's gateway, or completes one it made before.
func (m *Manager) CreateVSwitch(ctx context.Context, network, vlan int, spec protocol.VSwitchSpec) (protocol.VSwitch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var none protocol.VSwitch
	if err := checkVLAN(vlan); err != nil {
		return none, err
	}
	if err := checkGateways(spec.Gateways); err != nil {
		return none, err
	}
	links, bridge, err := m.ownNetwork(ctx, network)
	if err != nil {
		return none, err
	}
	name := vlanName(network, vlan)
	vswitch, exists := findLink(links, name)
	if exists && !isOwnVSwitch(vswitch, bridge.Name) {
		return none, fail(protocol.CodeConflict, "an interface %s exists that this daemon did not make", name)
	}
	missing, perr := m.missingGateways(ctx, vswitch, spec.Gateways)
	if perr != nil {
		return none, perr
	}
	if !exists {
		if err := m.sys.AddVLAN(ctx, name, vswitchAlias, bridge.Name, vlan); err != nil {
			return none, err
		}
	}
	for _, gateway := range missing {
		if err := m.sys.AddAddress(ctx, name, gateway); err != nil {
			return none, err
		}
	}
	if err := m.secure(ctx, network); err != nil {
		return none, err
	}
	return protocol.VSwitch{Network: network, VLAN: vlan, Name: name, Gateways: spec.Gateways}, nil
}

// Attach adds a vSwitch's VLAN to a host's uplink.
func (m *Manager) Attach(ctx context.Context, network, vlan, host int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	tap, err := m.ownAttachment(ctx, network, vlan, host)
	if err != nil {
		return err
	}
	return m.sys.AddPortVLAN(ctx, tap, vlan)
}

// Detach removes a vSwitch's VLAN from a host's uplink.
func (m *Manager) Detach(ctx context.Context, network, vlan, host int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	tap, err := m.ownAttachment(ctx, network, vlan, host)
	if err != nil {
		return err
	}
	return m.sys.DeletePortVLAN(ctx, tap, vlan)
}

// RouteDomain sends one more domain's names to a resolver on network's bridge.
func (m *Manager) RouteDomain(ctx context.Context, network int, domain string, spec protocol.DomainRouteSpec) (protocol.DomainRoute, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var none protocol.DomainRoute
	if err := checkDomain(domain); err != nil {
		return none, err
	}
	if !spec.Resolver.IsValid() || spec.Resolver.Port() == 0 {
		return none, fail(protocol.CodeInvalid, "a resolver is an address and a port, such as 198.51.100.1:5354")
	}
	_, bridge, err := m.ownNetwork(ctx, network)
	if err != nil {
		return none, err
	}
	onBridge := slices.ContainsFunc(bridge.Addresses, func(a netip.Prefix) bool { return a.Addr() == spec.Resolver.Addr() })
	if !onBridge {
		return none, fail(protocol.CodeRefused, "%s is not an address of %s", spec.Resolver.Addr(), bridge.Name)
	}
	current, err := m.sys.DomainRouting(ctx, bridge.Name)
	if err != nil {
		return none, err
	}
	if len(current.Resolvers) > 0 && !slices.Equal(current.Resolvers, []netip.AddrPort{spec.Resolver}) {
		return none, fail(protocol.CodeConflict, "%s already routes its domains to %s", bridge.Name, current.Resolvers[0])
	}
	domains := current.Domains
	if !slices.Contains(domains, domain) {
		domains = append(slices.Clone(domains), domain)
	}
	slices.Sort(domains)
	if err := m.sys.SetDomainRouting(ctx, bridge.Name, spec.Resolver, domains); err != nil {
		return none, err
	}
	return protocol.DomainRoute{Network: network, Resolver: spec.Resolver, Domains: domains}, nil
}

// RemoveNetwork removes network's bridge and everything the daemon made for it.
func (m *Manager) RemoveNetwork(ctx context.Context, network int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := checkNetworkID(network); err != nil {
		return err
	}
	links, err := m.sys.Links(ctx)
	if err != nil {
		return err
	}
	name := bridgeName(network)
	bridge, exists := findLink(links, name)
	if exists && !isOwnBridge(bridge) {
		return fail(protocol.CodeRefused, "the interface %s was not made by this daemon", name)
	}
	if err := m.sys.DeleteMasquerade(ctx, natTable(network)); err != nil {
		return err
	}
	if err := m.sys.DisallowDockerForward(ctx, name); err != nil {
		return err
	}
	if !exists {
		return nil
	}
	for _, link := range links {
		switch {
		case isOwnVSwitch(link, name):
			if err := m.sys.UntrustInterface(ctx, link.Name); err != nil {
				return err
			}
		case isOwnUplink(link, name):
		default:
			continue
		}
		if err := m.sys.DeleteLink(ctx, link.Name); err != nil {
			return err
		}
	}
	if err := m.sys.UntrustInterface(ctx, name); err != nil {
		return err
	}
	return m.sys.DeleteLink(ctx, name)
}

// ownNetwork reads the links and finds network's bridge, which the daemon must have made.
func (m *Manager) ownNetwork(ctx context.Context, network int) ([]Link, Link, error) {
	if err := checkNetworkID(network); err != nil {
		return nil, Link{}, err
	}
	links, err := m.sys.Links(ctx)
	if err != nil {
		return nil, Link{}, err
	}
	name := bridgeName(network)
	bridge, exists := findLink(links, name)
	if !exists {
		return nil, Link{}, fail(protocol.CodeNotFound, "network %d does not exist", network)
	}
	if !isOwnBridge(bridge) {
		return nil, Link{}, fail(protocol.CodeRefused, "the interface %s was not made by this daemon", name)
	}
	return links, bridge, nil
}

// ownAttachment finds the tap of a host that a vSwitch's VLAN goes on; the daemon must have made both.
func (m *Manager) ownAttachment(ctx context.Context, network, vlan, host int) (string, error) {
	if err := checkVLAN(vlan); err != nil {
		return "", err
	}
	if err := checkHostID(host); err != nil {
		return "", err
	}
	links, bridge, err := m.ownNetwork(ctx, network)
	if err != nil {
		return "", err
	}
	vswitch, exists := findLink(links, vlanName(network, vlan))
	if !exists || !isOwnVSwitch(vswitch, bridge.Name) {
		return "", fail(protocol.CodeNotFound, "network %d has no vSwitch %d", network, vlan)
	}
	tap, exists := findLink(links, tapName(network, host))
	if !exists || !isOwnUplink(tap, bridge.Name) {
		return "", fail(protocol.CodeNotFound, "network %d has no uplink for host %d", network, host)
	}
	return tap.Name, nil
}

// missingGateways names the gateways a link lacks, after checking that it holds no other and that each new one overlaps no route.
func (m *Manager) missingGateways(ctx context.Context, link Link, gateways []netip.Prefix) ([]netip.Prefix, error) {
	for _, address := range link.Addresses {
		if !slices.Contains(gateways, address) {
			return nil, fail(protocol.CodeConflict, "%s holds %s, which the request does not name", link.Name, address)
		}
	}
	var missing []netip.Prefix
	for _, gateway := range gateways {
		if !slices.Contains(link.Addresses, gateway) {
			missing = append(missing, gateway)
		}
	}
	if len(missing) == 0 {
		return nil, nil
	}
	routes, err := m.sys.Routes(ctx)
	if err != nil {
		return nil, err
	}
	for _, gateway := range missing {
		if route, overlaps := overlappingRoute(gateway, routes); overlaps {
			return nil, fail(protocol.CodeConflict, "%s overlaps the route %s on %s", gateway, route.Dst, route.Dev)
		}
	}
	return missing, nil
}

// secure puts network's interfaces in the firewall's zone and masquerades what leaves its subnets.
func (m *Manager) secure(ctx context.Context, network int) error {
	links, err := m.sys.Links(ctx)
	if err != nil {
		return err
	}
	name := bridgeName(network)
	var sources []netip.Prefix
	for _, link := range links {
		if link.Name != name && !isOwnVSwitch(link, name) {
			continue
		}
		if err := m.sys.TrustInterface(ctx, link.Name); err != nil {
			return err
		}
		for _, address := range link.Addresses {
			sources = append(sources, address.Masked())
		}
	}
	slices.SortFunc(sources, func(a, b netip.Prefix) int { return a.Addr().Compare(b.Addr()) })
	return m.sys.SetMasquerade(ctx, natTable(network), sources)
}

func findLink(links []Link, name string) (Link, bool) {
	for _, link := range links {
		if link.Name == name {
			return link, true
		}
	}
	return Link{Name: name}, false
}

func isOwnBridge(link Link) bool {
	return link.Kind == "bridge" && link.VLANFiltering && link.Alias == networkAlias
}

func isOwnVSwitch(link Link, bridge string) bool {
	return link.Kind == "vlan" && link.Parent == bridge && link.Alias == vswitchAlias
}

func isOwnUplink(link Link, bridge string) bool {
	return link.Kind == "tun" && link.Master == bridge && strings.HasPrefix(link.Alias, uplinkAliasPrefix)
}
