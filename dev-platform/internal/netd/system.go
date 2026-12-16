// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package netd is the dev platform's network daemon: a user's links and their root in the system trust store, each
// request checked against its own limit.
package netd

import (
	"context"
	"net/netip"
	"os"

	"github.com/a-h-i/autark8s/dev-platform/internal/iproute"
)

// Exec runs one of the workstation's tools with a fixed argument list and returns what it printed.
type Exec = iproute.Exec

// ToolError is a tool that is not installed, or that failed.
type ToolError = iproute.ToolError

// toolDirs are the only folders a tool is run from.
var toolDirs = iproute.ToolDirs

// System is the workstation as the daemon reads and changes it.
type System interface {
	Links(ctx context.Context) ([]iproute.Link, error)
	Routes(ctx context.Context) ([]iproute.Route, error)
	// AddLink makes a link, down, with an alias, and its other end, protocol.InsideLink, in a network namespace.
	AddLink(ctx context.Context, name, alias string, netns *os.File) error
	// SecureLink has a link take only what its routes lead back to, and the workstation forward nothing that arrives on
	// it, take no redirect from it and speak no IPv6 on it.
	SecureLink(ctx context.Context, name string) error
	// BringUp sets a link up, as a port of master when one is named.
	BringUp(ctx context.Context, name, master string) error
	DeleteLink(ctx context.Context, name string) error
	AddAddress(ctx context.Context, link string, address netip.Prefix) error
	// AddRoute fails with a conflict when the range has a route.
	AddRoute(ctx context.Context, link string, to netip.Prefix, via netip.Addr) error
	DeleteRoute(ctx context.Context, link string, to netip.Prefix) error
	// StopForwarding has the workstation forward nothing from or to any link, whatever its other rules and settings are.
	StopForwarding(ctx context.Context) error
	// RemoveForwardRules removes what StopForwarding made; nothing there is removed.
	RemoveForwardRules(ctx context.Context) error
	// SetDomainRouting sends only the domain's names to the resolver, through the link, in place of what it sent.
	SetDomainRouting(ctx context.Context, link string, resolver netip.AddrPort, domain string) error
	// TrustStore finds the workstation's system trust store; one the daemon does not handle is unsupported.
	TrustStore(ctx context.Context) (TrustStore, error)
}
