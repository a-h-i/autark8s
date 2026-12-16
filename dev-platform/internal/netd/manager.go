// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package netd

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync"

	"github.com/a-h-i/autark8s/dev-platform/internal/iproute"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// Manager carries out the requests on a System, one at a time. It keeps nothing: what exists is read from the System.
type Manager struct {
	mu  sync.Mutex
	sys System
	// rootsMu guards rootsBusy: the users with a request on their root under way.
	rootsMu   sync.Mutex
	rootsBusy map[uint32]bool
}

// NewManager returns a Manager of a System.
func NewManager(sys System) *Manager {
	return &Manager{sys: sys, rootsBusy: map[uint32]bool{}}
}

// MakeLink makes the link between the workstation and a namespace's network namespace, which uid must own, or sets the
// gateways and the resolver of the one it made before. A link to another network namespace is replaced.
func (m *Manager) MakeLink(ctx context.Context, uid uint32, namespace string, netns NetNS, spec protocol.LinkSpec) (protocol.Link, error) {
	if err := checkLink(uid, namespace, netns, spec); err != nil {
		return protocol.Link{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	links, err := m.links(ctx)
	if err != nil {
		return protocol.Link{}, err
	}
	link, owner, found := linkOf(links, uid, namespace)
	if found && owner.NetNS != netns.Inode {
		if err := m.sys.DeleteLink(ctx, link.Name); err != nil {
			return protocol.Link{}, err
		}
		link, found = iproute.Link{}, false
	}
	if !found {
		if link.Name, err = freeName(links); err != nil {
			return protocol.Link{}, err
		}
	}
	routes, err := m.sys.Routes(ctx)
	if err != nil {
		return protocol.Link{}, err
	}
	for _, gateway := range spec.Gateways {
		others := slices.DeleteFunc(slices.Clone(routes), func(r iproute.Route) bool { return r.Dev == link.Name })
		if route, overlaps := overlappingRoute(gateway, others); overlaps {
			return protocol.Link{}, fail(protocol.CodeConflict, "%s overlaps the route %s on %s", gateway, route.Dst, route.Dev)
		}
	}
	if !found {
		alias := protocol.LinkOwner{UID: uid, Namespace: namespace, NetNS: netns.Inode}.Alias()
		if err := m.sys.AddLink(ctx, link.Name, alias, netns.File); err != nil {
			return protocol.Link{}, err
		}
	}
	made, err := m.setLink(ctx, link, routes, protocol.NamespaceSuffix(namespace, uid), spec)
	if err != nil && !found {
		ctx = context.WithoutCancel(ctx)
		err = errors.Join(err, m.sys.DeleteLink(ctx, link.Name), m.removeUnusedRules(ctx))
	}
	made.Namespace = namespace
	return made, err
}

// links reads the workstation's interfaces, without the links a daemon that ended had not marked yet, which it deletes:
// the daemon's names on a link of its kind, with no alias.
func (m *Manager) links(ctx context.Context) ([]iproute.Link, error) {
	links, err := m.sys.Links(ctx)
	if err != nil {
		return nil, err
	}
	kept := links[:0]
	for _, link := range links {
		if link.Kind != "veth" || link.Alias != "" || !protocol.IsLinkName(link.Name) {
			kept = append(kept, link)
			continue
		}
		if err := m.sys.DeleteLink(ctx, link.Name); err != nil {
			return nil, err
		}
	}
	return kept, nil
}

// removeUnusedRules removes the rules against forwarding once no link is left.
func (m *Manager) removeUnusedRules(ctx context.Context) error {
	links, err := m.sys.Links(ctx)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(links, func(l iproute.Link) bool { _, marked := protocol.ParseLinkAlias(l.Alias); return marked }) {
		return nil
	}
	return m.sys.RemoveForwardRules(ctx)
}

// setLink brings a link that exists in line with a request. It is secured before it is up.
func (m *Manager) setLink(ctx context.Context, link iproute.Link, routes []iproute.Route, suffix string, spec protocol.LinkSpec) (protocol.Link, error) {
	if err := m.sys.SecureLink(ctx, link.Name); err != nil {
		return protocol.Link{}, err
	}
	if err := m.sys.StopForwarding(ctx); err != nil {
		return protocol.Link{}, err
	}
	if err := m.sys.SetDomainRouting(ctx, link.Name, spec.Resolver, suffix); err != nil {
		return protocol.Link{}, err
	}
	if len(link.Addresses) == 0 {
		address, err := freeAddress(routes)
		if err != nil {
			return protocol.Link{}, err
		}
		if err := m.sys.AddAddress(ctx, link.Name, address); err != nil {
			return protocol.Link{}, err
		}
		link.Addresses = []netip.Prefix{address}
	}
	if err := m.sys.BringUp(ctx, link.Name, ""); err != nil {
		return protocol.Link{}, err
	}
	workstation := link.Addresses[0]
	inside := netip.PrefixFrom(workstation.Addr().Next(), workstation.Bits())
	wanted := make([]netip.Prefix, len(spec.Gateways))
	for i, gateway := range spec.Gateways {
		wanted[i] = gateway.Masked()
	}
	for _, route := range routes {
		switch i := slices.Index(wanted, route.Dst); {
		case route.Dev != link.Name || !route.Via.IsValid():
		case i >= 0:
			wanted = slices.Delete(wanted, i, i+1)
		default:
			if err := m.sys.DeleteRoute(ctx, link.Name, route.Dst); err != nil {
				return protocol.Link{}, err
			}
		}
	}
	for _, subnet := range wanted {
		if err := m.sys.AddRoute(ctx, link.Name, subnet, inside.Addr()); err != nil {
			return protocol.Link{}, err
		}
	}
	return protocol.Link{Name: link.Name, Workstation: workstation, Inside: inside, Suffix: suffix}, nil
}

// RemoveLink removes the link of uid's namespace, with its routes and the names it routes; one not there is removed.
func (m *Manager) RemoveLink(ctx context.Context, uid uint32, namespace string) error {
	if err := checkNamespace(namespace); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	links, err := m.links(ctx)
	if err != nil {
		return err
	}
	if link, _, found := linkOf(links, uid, namespace); found {
		if err := m.sys.DeleteLink(ctx, link.Name); err != nil {
			return err
		}
	}
	return m.removeUnusedRules(ctx)
}

// checkLink holds a request for a link to its limits, with nothing read from the workstation.
func checkLink(uid uint32, namespace string, netns NetNS, spec protocol.LinkSpec) error {
	if err := checkNamespace(namespace); err != nil {
		return err
	}
	if err := checkGateways(spec.Gateways); err != nil {
		return err
	}
	if err := checkResolver(spec.Resolver, spec.Gateways); err != nil {
		return err
	}
	if netns.Owner != uid {
		return fail(protocol.CodeRefused, "the network namespace is not one of yours")
	}
	return nil
}

// linkOf finds the link the daemon made for a user's namespace.
func linkOf(links []iproute.Link, uid uint32, namespace string) (iproute.Link, protocol.LinkOwner, bool) {
	for _, link := range links {
		if owner, marked := protocol.ParseLinkAlias(link.Alias); marked && owner.UID == uid && owner.Namespace == namespace {
			return link, owner, true
		}
	}
	return iproute.Link{}, protocol.LinkOwner{}, false
}

// freeName picks the lowest of the daemon's names that no interface has.
func freeName(links []iproute.Link) (string, error) {
	for number := range protocol.MaxLinks {
		name := protocol.LinkName(number)
		if _, taken := iproute.LinkNamed(links, name); !taken {
			return name, nil
		}
	}
	return "", fail(protocol.CodeConflict, "this workstation holds %d links already", protocol.MaxLinks)
}

// freeAddress picks a link's address on the workstation, the first of the lowest /30 that no route overlaps; the second is the inside end's.
func freeAddress(routes []iproute.Route) (netip.Prefix, error) {
	pool := protocol.LinkRange()
	for subnet := netip.PrefixFrom(pool.Addr(), 30); pool.Contains(subnet.Addr()); subnet = netip.PrefixFrom(lastAddress(subnet).Next(), 30) {
		if _, overlaps := overlappingRoute(subnet, routes); !overlaps {
			return netip.PrefixFrom(subnet.Addr().Next(), 30), nil
		}
	}
	return netip.Prefix{}, fail(protocol.CodeConflict, "the workstation's routes leave no /30 of %s free for the link", pool)
}
