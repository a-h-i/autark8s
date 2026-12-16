// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package netd

import (
	"fmt"
	"net/netip"
	"slices"

	"github.com/a-h-i/autark8s/dev-platform/internal/iproute"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

func fail(code protocol.ErrorCode, format string, args ...any) *protocol.Error {
	return &protocol.Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// checkGateway holds one gateway address to the allow-list.
func checkGateway(gateway netip.Prefix) *protocol.Error {
	if !gateway.IsValid() || !gateway.Addr().Is4() {
		return fail(protocol.CodeInvalid, "a gateway is an IPv4 address with a prefix length, such as 198.51.100.1/24")
	}
	if gateway.Bits() > 30 {
		return fail(protocol.CodeInvalid, "%s: a gateway's prefix is /30 or shorter", gateway)
	}
	allowed := false
	for _, r := range protocol.AllowedRanges() {
		if r.Bits() <= gateway.Bits() && r.Contains(gateway.Addr()) {
			allowed = true
		}
	}
	if !allowed {
		return fail(protocol.CodeRefused, "%s is outside the private and documentation ranges", gateway)
	}
	if gateway.Bits() < protocol.WidestGateway {
		return fail(protocol.CodeRefused, "%s: a gateway's prefix is /%d or longer", gateway, protocol.WidestGateway)
	}
	if gateway.Addr() == gateway.Masked().Addr() || gateway.Addr() == lastAddress(gateway) {
		return fail(protocol.CodeInvalid, "%s is its subnet's network or broadcast address", gateway)
	}
	return nil
}

// checkGateways holds a request's gateways to the allow-list and to each other.
func checkGateways(gateways []netip.Prefix) *protocol.Error {
	if len(gateways) == 0 || len(gateways) > protocol.MaxLinkGateways {
		return fail(protocol.CodeInvalid, "a request names 1 to %d gateways", protocol.MaxLinkGateways)
	}
	for i, gateway := range gateways {
		if err := checkGateway(gateway); err != nil {
			return err
		}
		for _, other := range gateways[:i] {
			if other.Masked().Overlaps(gateway.Masked()) {
				return fail(protocol.CodeInvalid, "%s and %s overlap", other, gateway)
			}
		}
	}
	return nil
}

// checkResolver holds a resolver to an address of the namespace's own gateways, and a port.
func checkResolver(resolver netip.AddrPort, gateways []netip.Prefix) *protocol.Error {
	if !resolver.IsValid() || resolver.Port() == 0 {
		return fail(protocol.CodeInvalid, "a resolver is an address and a port, such as 198.51.100.1:10053")
	}
	if !slices.ContainsFunc(gateways, func(g netip.Prefix) bool { return g.Addr() == resolver.Addr() }) {
		return fail(protocol.CodeRefused, "the resolver %s is not one of the request's gateways", resolver.Addr())
	}
	return nil
}

func lastAddress(prefix netip.Prefix) netip.Addr {
	raw := prefix.Masked().Addr().As4()
	for bit := prefix.Bits(); bit < 32; bit++ {
		raw[bit/8] |= 1 << (7 - bit%8)
	}
	return netip.AddrFrom4(raw)
}

// overlappingRoute finds a route of the workstation that a subnet would overlap. A route that covers everything
// does not count: a default route, or one of the two halves a VPN replaces it with.
func overlappingRoute(subnet netip.Prefix, routes []iproute.Route) (iproute.Route, bool) {
	for _, route := range routes {
		if route.Type == "broadcast" || route.Dst.Bits() <= 1 {
			continue
		}
		if route.Dst.Overlaps(subnet.Masked()) {
			return route, true
		}
	}
	return iproute.Route{}, false
}

// checkNamespace holds a namespace's name to one label, so that the suffix made from it is under its user's.
func checkNamespace(name string) *protocol.Error {
	if !protocol.IsLabel(name) {
		return fail(protocol.CodeInvalid, "%q is not a namespace's name: one label of 1 to 63 lower-case letters, digits and hyphens, not starting or ending with a hyphen", name)
	}
	return nil
}
