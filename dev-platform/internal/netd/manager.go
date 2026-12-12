// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package netd

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// Manager carries out the requests on a System, one at a time. It keeps nothing: what exists is read from the System.
type Manager struct {
	mu  sync.Mutex
	sys System
}

// NewManager returns a Manager of a System.
func NewManager(sys System) *Manager {
	return &Manager{sys: sys}
}

// CreateNetwork makes network's bridge with its gateways for uid, or completes one it made for uid before and sets its
// gateways to the list.
func (m *Manager) CreateNetwork(ctx context.Context, network int, uid uint32, spec protocol.NetworkSpec) (protocol.Network, error) {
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
	if err := m.checkFirewalld(ctx); err != nil {
		return none, err
	}
	links, err := m.sys.Links(ctx)
	if err != nil {
		return none, err
	}
	name := protocol.BridgeName(network)
	bridge, exists, err := m.withoutLeftover(ctx, links, name, "bridge")
	if err != nil {
		return none, err
	}
	if exists {
		if err := checkOwner(bridge, network, uid); err != nil {
			return none, err
		}
	}
	added, removed, err := m.gatewayChange(ctx, bridge, spec.Gateways)
	if err != nil {
		return none, err
	}
	if err := m.keepsResolver(ctx, name, removed); err != nil {
		return none, err
	}
	if err := m.present(ctx, exists, name, "", func() error { return m.sys.AddBridge(ctx, name, protocol.NetworkAlias(uid)) }); err != nil {
		return none, err
	}
	if err := m.secure(ctx, network, removed); err != nil {
		return none, err
	}
	if err := m.changeGateways(ctx, name, added, removed); err != nil {
		return none, err
	}
	if err := m.secure(ctx, network, nil); err != nil {
		return none, err
	}
	if err := m.sys.AllowDockerForward(ctx, name); err != nil {
		return none, err
	}
	return protocol.Network{ID: network, Name: name, Gateways: spec.Gateways}, nil
}

// CreateUplink makes a host's tap on uid's network, owned by uid.
func (m *Manager) CreateUplink(ctx context.Context, network, host int, uid uint32) (protocol.Uplink, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var none protocol.Uplink
	if err := checkHostID(host); err != nil {
		return none, err
	}
	if err := m.checkFirewalld(ctx); err != nil {
		return none, err
	}
	links, bridge, err := m.securedNetwork(ctx, network, uid)
	if err != nil {
		return none, err
	}
	name := protocol.TapName(network, host)
	uplink := protocol.Uplink{Network: network, Host: host, Name: name, UID: uid}
	tap, exists, err := m.withoutLeftover(ctx, links, name, "tun")
	if err != nil {
		return none, err
	}
	if !exists {
		return uplink, m.sys.AddTap(ctx, name, uplinkAlias(uid), uid, bridge.Name)
	}
	_, marked := uplinkOwner(tap.Alias)
	if tap.Kind != "tun" || !marked || (tap.Master != "" && tap.Master != bridge.Name) {
		return none, fail(protocol.CodeConflict, "an interface %s exists that this daemon did not make", name)
	}
	if tap.Alias != uplinkAlias(uid) {
		return none, fail(protocol.CodeConflict, "the uplink %s belongs to another user", name)
	}
	return uplink, m.sys.BringUp(ctx, name, bridge.Name)
}

// CreateVSwitch makes a VLAN interface of uid's network with each subnet's gateway, or completes one it made before and
// sets its gateways to the list.
func (m *Manager) CreateVSwitch(ctx context.Context, network, vlan int, uid uint32, spec protocol.VSwitchSpec) (protocol.VSwitch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var none protocol.VSwitch
	if err := checkVLAN(vlan); err != nil {
		return none, err
	}
	if err := checkGateways(spec.Gateways); err != nil {
		return none, err
	}
	if err := m.checkFirewalld(ctx); err != nil {
		return none, err
	}
	links, bridge, err := m.securedNetwork(ctx, network, uid)
	if err != nil {
		return none, err
	}
	name := protocol.VLANName(network, vlan)
	vswitch, exists, err := m.withoutLeftover(ctx, links, name, "vlan")
	if err != nil {
		return none, err
	}
	if exists && !isOwnVSwitch(vswitch, bridge.Name) {
		return none, fail(protocol.CodeConflict, "an interface %s exists that this daemon did not make", name)
	}
	added, removed, err := m.gatewayChange(ctx, vswitch, spec.Gateways)
	if err != nil {
		return none, err
	}
	if err := m.present(ctx, exists, name, "", func() error { return m.sys.AddVLAN(ctx, name, vswitchAlias, bridge.Name, vlan) }); err != nil {
		return none, err
	}
	if len(removed) > 0 {
		if err := m.secure(ctx, network, removed); err != nil {
			return none, err
		}
	}
	if err := m.changeGateways(ctx, name, added, removed); err != nil {
		return none, err
	}
	if err := m.secure(ctx, network, nil); err != nil {
		return none, err
	}
	return protocol.VSwitch{Network: network, VLAN: vlan, Name: name, Gateways: spec.Gateways}, nil
}

// Attach adds a vSwitch's VLAN to a host's uplink, on uid's network.
func (m *Manager) Attach(ctx context.Context, network, vlan, host int, uid uint32) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	tap, err := m.ownAttachment(ctx, network, vlan, host, uid)
	if err != nil {
		return err
	}
	return m.sys.AddPortVLAN(ctx, tap, vlan)
}

// Detach removes a vSwitch's VLAN from a host's uplink, on uid's network.
func (m *Manager) Detach(ctx context.Context, network, vlan, host int, uid uint32) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	tap, err := m.ownAttachment(ctx, network, vlan, host, uid)
	if err != nil {
		return err
	}
	return m.sys.DeletePortVLAN(ctx, tap, vlan)
}

// RouteDomain sends one more domain's names to a resolver on the bridge of uid's network.
func (m *Manager) RouteDomain(ctx context.Context, network int, domain string, uid uint32, spec protocol.DomainRouteSpec) (protocol.DomainRoute, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var none protocol.DomainRoute
	if err := checkDomain(domain); err != nil {
		return none, err
	}
	if !spec.Resolver.IsValid() || spec.Resolver.Port() == 0 {
		return none, fail(protocol.CodeInvalid, "a resolver is an address and a port, such as 198.51.100.1:5354")
	}
	_, bridge, err := m.securedNetwork(ctx, network, uid)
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

// RemoveDomain stops sending one domain's names to the resolver of uid's network; with the last one goes the resolver.
func (m *Manager) RemoveDomain(ctx context.Context, network int, domain string, uid uint32) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := checkDomain(domain); err != nil {
		return err
	}
	_, bridge, err := m.ownNetwork(ctx, network, uid)
	if err != nil {
		return err
	}
	current, err := m.sys.DomainRouting(ctx, bridge.Name)
	if err != nil {
		return err
	}
	rest := slices.DeleteFunc(slices.Clone(current.Domains), func(d string) bool { return d == domain })
	switch {
	case len(rest) == 0 && len(current.Domains) == 0 && len(current.Resolvers) == 0:
		return nil
	case len(rest) == 0:
		return m.sys.RevertDomainRouting(ctx, bridge.Name)
	case len(rest) == len(current.Domains):
		return nil
	case len(current.Resolvers) == 0:
		return fail(protocol.CodeConflict, "%s routes its domains to no resolver: route a domain again first", bridge.Name)
	}
	return m.sys.SetDomainRouting(ctx, bridge.Name, current.Resolvers[0], rest)
}

// RemoveUplink removes a host's tap from uid's network, detached from every vSwitch first; a tap held open is kept.
func (m *Manager) RemoveUplink(ctx context.Context, network, host int, uid uint32) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := checkHostID(host); err != nil {
		return err
	}
	links, bridge, err := m.ownNetwork(ctx, network, uid)
	if err != nil {
		return err
	}
	name := protocol.TapName(network, host)
	tap, exists := findLink(links, name)
	switch {
	case !exists:
		return nil
	case isLeftover(links, tap, "tun"):
		return m.sys.DeleteLink(ctx, name)
	}
	owner, marked := uplinkOwner(tap.Alias)
	if tap.Kind != "tun" || !marked || (tap.Master != "" && tap.Master != bridge.Name) {
		return fail(protocol.CodeConflict, "an interface %s exists that this daemon did not make", name)
	}
	if owner != uid && uid != 0 {
		return fail(protocol.CodeConflict, "the uplink %s belongs to another user", name)
	}
	if tap.Carrier {
		return fail(protocol.CodeConflict, "the uplink %s is held open, by a running VM: stop it first", name)
	}
	for _, link := range links {
		if tap.Master == "" || !isOwnVSwitch(link, bridge.Name) {
			continue
		}
		if err := m.sys.DeletePortVLAN(ctx, name, link.VLAN); err != nil {
			return err
		}
	}
	return m.sys.DeleteLink(ctx, name)
}

// RemoveVSwitch removes a VLAN interface of uid's network, with its gateways and every host's attachment to it.
func (m *Manager) RemoveVSwitch(ctx context.Context, network, vlan int, uid uint32) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := checkVLAN(vlan); err != nil {
		return err
	}
	links, bridge, err := m.ownNetwork(ctx, network, uid)
	if err != nil {
		return err
	}
	name := protocol.VLANName(network, vlan)
	vswitch, exists := findLink(links, name)
	if exists && !isNetworkPart(links, vswitch, bridge.Name) {
		return fail(protocol.CodeConflict, "an interface %s exists that this daemon did not make", name)
	}
	if err := m.secure(ctx, network, vswitch.Addresses); err != nil {
		return err
	}
	for _, link := range links {
		if !isOwnUplink(link, bridge.Name) {
			continue
		}
		if err := m.sys.DeletePortVLAN(ctx, link.Name, vlan); err != nil {
			return err
		}
	}
	if exists {
		if err := m.sys.DeleteLink(ctx, name); err != nil {
			return err
		}
	}
	if err := m.sys.DeleteBridgeVLAN(ctx, bridge.Name, vlan); err != nil {
		return err
	}
	return m.secure(ctx, network, nil)
}

// RemoveNetwork removes uid's network, its links before its rules: its bridge and everything the daemon made for it, whole or half made.
func (m *Manager) RemoveNetwork(ctx context.Context, network int, uid uint32) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := checkNetworkID(network); err != nil {
		return err
	}
	links, err := m.sys.Links(ctx)
	if err != nil {
		return err
	}
	name := protocol.BridgeName(network)
	bridge, exists := findLink(links, name)
	if exists && !isLeftover(links, bridge, "bridge") {
		if err := checkOwner(bridge, network, uid); err != nil {
			return err
		}
	}
	for _, link := range links {
		if !isNetworkPart(links, link, name) {
			continue
		}
		if err := m.sys.DeleteLink(ctx, link.Name); err != nil {
			return err
		}
	}
	if exists {
		if err := m.sys.DeleteLink(ctx, name); err != nil {
			return err
		}
	}
	if err := m.sys.DisallowDockerForward(ctx, name); err != nil {
		return err
	}
	return m.sys.DeleteNetworkRules(ctx, natTable(network))
}

// securedNetwork is ownNetwork, after putting back the network's rules.
func (m *Manager) securedNetwork(ctx context.Context, network int, uid uint32) ([]Link, Link, error) {
	links, bridge, err := m.ownNetwork(ctx, network, uid)
	if err != nil {
		return nil, Link{}, err
	}
	return links, bridge, m.secure(ctx, network, nil)
}

// present makes a link that does not exist, and sets one that does up.
func (m *Manager) present(ctx context.Context, exists bool, name, master string, add func() error) error {
	if exists {
		return m.sys.BringUp(ctx, name, master)
	}
	return add()
}

// ownNetwork reads the links and finds network's bridge, which the daemon must have made for uid.
func (m *Manager) ownNetwork(ctx context.Context, network int, uid uint32) ([]Link, Link, error) {
	if err := checkNetworkID(network); err != nil {
		return nil, Link{}, err
	}
	links, err := m.sys.Links(ctx)
	if err != nil {
		return nil, Link{}, err
	}
	bridge, exists := findLink(links, protocol.BridgeName(network))
	if !exists || isLeftover(links, bridge, "bridge") {
		return nil, Link{}, fail(protocol.CodeNotFound, "network %d does not exist", network)
	}
	if err := checkOwner(bridge, network, uid); err != nil {
		return nil, Link{}, err
	}
	return links, bridge, nil
}

// ownAttachment finds the tap of a host that a vSwitch's VLAN goes on; the daemon must have made both on uid's network.
func (m *Manager) ownAttachment(ctx context.Context, network, vlan, host int, uid uint32) (string, error) {
	if err := checkVLAN(vlan); err != nil {
		return "", err
	}
	if err := checkHostID(host); err != nil {
		return "", err
	}
	links, bridge, err := m.securedNetwork(ctx, network, uid)
	if err != nil {
		return "", err
	}
	vswitch, exists := findLink(links, protocol.VLANName(network, vlan))
	if !exists || !isOwnVSwitch(vswitch, bridge.Name) {
		return "", fail(protocol.CodeNotFound, "network %d has no vSwitch %d", network, vlan)
	}
	tap, exists := findLink(links, protocol.TapName(network, host))
	if !exists || !isOwnUplink(tap, bridge.Name) {
		return "", fail(protocol.CodeNotFound, "network %d has no uplink for host %d", network, host)
	}
	return tap.Name, nil
}

// withoutLeftover finds a link by name, after deleting it when it is one the daemon began and never marked.
func (m *Manager) withoutLeftover(ctx context.Context, links []Link, name, kind string) (Link, bool, error) {
	link, exists := findLink(links, name)
	if !exists || !isLeftover(links, link, kind) {
		return link, exists, nil
	}
	return Link{Name: name}, false, m.sys.DeleteLink(ctx, name)
}

// gatewayChange names the gateways a link lacks and the ones it holds that the list does not name, after checking that
// each one added overlaps no route but those of the ones removed.
func (m *Manager) gatewayChange(ctx context.Context, link Link, gateways []netip.Prefix) (added, removed []netip.Prefix, err error) {
	for _, address := range link.Addresses {
		if !slices.Contains(gateways, address) {
			removed = append(removed, address)
		}
	}
	for _, gateway := range gateways {
		if !slices.Contains(link.Addresses, gateway) {
			added = append(added, gateway)
		}
	}
	if len(added) == 0 {
		return nil, removed, nil
	}
	routes, err := m.sys.Routes(ctx)
	if err != nil {
		return nil, nil, err
	}
	routes = slices.DeleteFunc(slices.Clone(routes), func(route Route) bool {
		return route.Dev == link.Name && slices.ContainsFunc(removed, func(r netip.Prefix) bool { return r.Masked().Overlaps(route.Dst) })
	})
	for _, gateway := range added {
		if route, overlaps := overlappingRoute(gateway, routes); overlaps {
			return nil, nil, fail(protocol.CodeConflict, "%s overlaps the route %s on %s", gateway, route.Dst, route.Dev)
		}
	}
	return added, removed, nil
}

// keepsResolver refuses to remove the gateway that the bridge's routed domains are sent to.
func (m *Manager) keepsResolver(ctx context.Context, bridge string, removed []netip.Prefix) error {
	if len(removed) == 0 {
		return nil
	}
	routing, err := m.sys.DomainRouting(ctx, bridge)
	var failure *protocol.Error
	if errors.As(err, &failure) && failure.Code == protocol.CodeUnsupported {
		return nil // without systemd-resolved, no domain is routed
	}
	if err != nil {
		return err
	}
	for _, resolver := range routing.Resolvers {
		for _, gateway := range removed {
			if gateway.Addr() == resolver.Addr() {
				return fail(protocol.CodeConflict, "%s is the resolver of the domains %s routes: remove them first", resolver, bridge)
			}
		}
	}
	return nil
}

// changeGateways removes before it adds: a new gateway in an old one's subnet would be a secondary address, deleted with it.
func (m *Manager) changeGateways(ctx context.Context, link string, added, removed []netip.Prefix) error {
	for _, gateway := range removed {
		if err := m.sys.DeleteAddress(ctx, link, gateway); err != nil {
			return err
		}
	}
	for _, gateway := range added {
		if err := m.sys.AddAddress(ctx, link, gateway); err != nil {
			return err
		}
	}
	return nil
}

// secure sets the rules for network's subnets but those of the gateways it leaves out.
func (m *Manager) secure(ctx context.Context, network int, without []netip.Prefix) error {
	links, err := m.sys.Links(ctx)
	if err != nil {
		return err
	}
	name := protocol.BridgeName(network)
	var sources []netip.Prefix
	for _, link := range links {
		if link.Name != name && !isOwnVSwitch(link, name) {
			continue
		}
		for _, address := range link.Addresses {
			if !slices.Contains(without, address) {
				sources = append(sources, address.Masked())
			}
		}
	}
	slices.SortFunc(sources, func(a, b netip.Prefix) int { return a.Addr().Compare(b.Addr()) })
	return m.sys.SetNetworkRules(ctx, natTable(network), name, sources)
}

// checkFirewalld refuses a request that makes an interface while a running firewalld would not hold it in the zone, now
// or after its next reload.
func (m *Manager) checkFirewalld(ctx context.Context) error {
	binding, err := m.sys.FirewalldBinding(ctx)
	if err != nil || !binding.Running {
		return err
	}
	var major, minor, patch int
	if _, err := fmt.Sscanf(binding.Version, "%d.%d.%d", &major, &minor, &patch); err == nil && major == 0 && (minor < 6 || minor == 6 && patch < 4) {
		return fail(protocol.CodeUnsupported, "firewalld %s does not match an interface wildcard; the daemon needs firewalld 0.6.4 or later", binding.Version)
	}
	var missing []string
	if !binding.Permanent {
		missing = append(missing, "firewall-cmd --permanent --zone="+firewalldZone+" --add-interface="+interfaceWildcard)
	}
	if !binding.Runtime {
		missing = append(missing, "firewall-cmd --zone="+firewalldZone+" --add-interface="+interfaceWildcard)
	}
	switch {
	case len(missing) == 2:
		return fail(protocol.CodeUnsupported, "firewalld's zone %s does not hold the interfaces %s; as root, run: %s", firewalldZone, interfaceWildcard, strings.Join(missing, " && "))
	case !binding.Permanent:
		return fail(protocol.CodeUnsupported, "firewalld's zone %s holds the interfaces %s only until its next reload; as root, run: %s", firewalldZone, interfaceWildcard, missing[0])
	case !binding.Runtime:
		return fail(protocol.CodeUnsupported, "firewalld's zone %s holds the interfaces %s only from its next reload; as root, run: %s", firewalldZone, interfaceWildcard, missing[0])
	}
	return nil
}

func findLink(links []Link, name string) (Link, bool) {
	for _, link := range links {
		if link.Name == name {
			return link, true
		}
	}
	return Link{Name: name}, false
}

// checkOwner holds a bridge to being the daemon's, and uid's; root passes for any user.
func checkOwner(bridge Link, network int, uid uint32) *protocol.Error {
	owner, marked := protocol.NetworkOwner(bridge.Alias)
	if bridge.Kind != "bridge" || !bridge.VLANFiltering || !marked {
		return fail(protocol.CodeRefused, "the interface %s was not made by this daemon", bridge.Name)
	}
	if owner != uid && uid != 0 {
		return fail(protocol.CodeRefused, "network %d belongs to another user", network)
	}
	return nil
}

func isOwnVSwitch(link Link, bridge string) bool {
	return link.Kind == "vlan" && link.Parent == bridge && link.Alias == vswitchAlias
}

func isOwnUplink(link Link, bridge string) bool {
	_, marked := uplinkOwner(link.Alias)
	return link.Kind == "tun" && link.Master == bridge && marked
}

// isLeftover says whether a link is one the daemon began and never marked: its kind, and nothing else on it yet.
func isLeftover(links []Link, link Link, kind string) bool {
	if link.Kind != kind || link.Alias != "" || link.Master != "" || len(link.Addresses) != 0 {
		return false
	}
	return !slices.ContainsFunc(links, func(other Link) bool { return other.Master == link.Name })
}

// isNetworkPart says whether a link is a tap or a VLAN interface the daemon made, or began, for a bridge.
func isNetworkPart(links []Link, link Link, bridge string) bool {
	switch {
	case isNumbered(link.Name, bridge+"-h"):
		_, marked := uplinkOwner(link.Alias)
		return link.Kind == "tun" && (marked || isLeftover(links, link, "tun"))
	case isNumbered(link.Name, bridge+"."):
		return link.Kind == "vlan" && link.Parent == bridge && (link.Alias == vswitchAlias || isLeftover(links, link, "vlan"))
	}
	return false
}
