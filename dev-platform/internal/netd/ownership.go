// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package netd

import (
	"slices"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// ownership is what an interface is to the caller of a request.
type ownership int

const (
	// missing: no interface has the name.
	missing ownership = iota
	// leftover: one the daemon began and never marked.
	leftover
	// mine: the daemon's, and the caller's to act on: their own, a VLAN interface on the bridge, or any for root.
	mine
	// othersOwn: the daemon's, and another user's.
	othersOwn
	// foreign: not the daemon's.
	foreign
)

// The kinds of link the daemon makes, as the kernel names them.
const (
	kindBridge = "bridge"
	kindTap    = "tun"
	kindVLAN   = "vlan"
)

// classify finds a link by name and says what it is to uid, as a link of a kind on a bridge.
func classify(links []Link, name, kind, bridge string, uid uint32) (Link, ownership) {
	link, exists := findLink(links, name)
	if !exists {
		return link, missing
	}
	return link, classifyLink(links, link, kind, bridge, uid)
}

// classifyLink says what a link is to uid, as a link of a kind on a bridge.
func classifyLink(links []Link, link Link, kind, bridge string, uid uint32) ownership {
	if isLeftover(links, link, kind, bridge) {
		return leftover
	}
	var owner uint32
	var marked bool
	switch kind {
	case kindBridge:
		owner, marked = protocol.NetworkOwner(link.Alias)
		marked = marked && link.Kind == kind && link.VLANFiltering
	case kindTap:
		owner, marked = uplinkOwner(link.Alias)
		marked = marked && link.Kind == kind && (link.Master == "" || link.Master == bridge)
	case kindVLAN:
		owner, marked = uid, isOwnVSwitch(link, bridge) // a vSwitch is its bridge's owner's
	}
	switch {
	case !marked:
		return foreign
	case owner != uid && uid != 0: // root acts for every user
		return othersOwn
	}
	return mine
}

// isLeftover says whether the daemon began a link and never marked it: its kind, on its bridge, with nothing on it.
func isLeftover(links []Link, link Link, kind, bridge string) bool {
	if link.Kind != kind || link.Alias != "" || link.Master != "" || len(link.Addresses) != 0 {
		return false
	}
	if kind == kindVLAN && link.Parent != bridge {
		return false
	}
	return !slices.ContainsFunc(links, func(other Link) bool { return other.Master == link.Name })
}

func isOwnVSwitch(link Link, bridge string) bool {
	return link.Kind == kindVLAN && link.Parent == bridge && link.Alias == vswitchAlias
}

// isUplinkOf says whether a link is a tap the daemon made, for any user, and a port of a bridge.
func isUplinkOf(link Link, bridge string) bool {
	_, marked := uplinkOwner(link.Alias)
	return link.Kind == kindTap && link.Master == bridge && marked
}

// partKind is the kind of link the daemon gives a name on a bridge: a host's tap, a vSwitch's VLAN interface, or none.
func partKind(name, bridge string) string {
	switch {
	case isNumbered(name, bridge+"-h"):
		return kindTap
	case isNumbered(name, bridge+"."):
		return kindVLAN
	}
	return ""
}

// refuseNetwork answers a request on a bridge that is another user's or not the daemon's.
func refuseNetwork(is ownership, bridge string, network int) *protocol.Error {
	if is == othersOwn {
		return fail(protocol.CodeRefused, "network %d belongs to another user", network)
	}
	return fail(protocol.CodeRefused, "the interface %s was not made by this daemon", bridge)
}

func notMadeHere(name string) *protocol.Error {
	return fail(protocol.CodeConflict, "an interface %s exists that this daemon did not make", name)
}

func othersUplink(name string) *protocol.Error {
	return fail(protocol.CodeConflict, "the uplink %s belongs to another user", name)
}
