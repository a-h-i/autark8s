// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package netd

import (
	"context"
	"encoding/pem"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/dev-platform/internal/iproute"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// fakeSystem is a workstation in memory: it holds what the daemon made and what the test put there.
type fakeSystem struct {
	links  map[string]*iproute.Link
	routes []iproute.Route
	// secured and up are the links secured and set up; insecure are those that were up before they were secured and guarded.
	secured, up, insecure map[string]bool
	// guarded is whether the rules against forwarding are there.
	guarded bool
	// routing is where systemd-resolved sends the names of each link's domain.
	routing map[string]fakeRouting
	// before runs ahead of each change, named by its method; an error stops the change.
	before func(ctx context.Context, change string) error
	// trust is the system trust store; nil when the workstation has none the daemon handles.
	trust *fakeTrust
}

type fakeRouting struct {
	resolver netip.AddrPort
	domain   string
}

// fakeTrust is a system trust store in memory: its anchors by name, and the bundle its last rebuild made.
type fakeTrust struct {
	anchors map[string][]byte
	bundle  [][]byte
	// rebuilds counts the rebuilds.
	rebuilds int
	// ignores: a rebuild leaves the bundle as it was.
	ignores bool
	// before runs ahead of each change, named by its method; an error stops the change.
	before func(change string) error
}

func (f *fakeTrust) step(change string) error {
	if f.before == nil {
		return nil
	}
	return f.before(change)
}

func (f *fakeTrust) Anchor(name string) ([]byte, error) { return f.anchors[name], nil }

func (f *fakeTrust) SetAnchor(name string, data []byte) error {
	if err := f.step("SetAnchor"); err != nil {
		return err
	}
	f.anchors[name] = data
	return nil
}

func (f *fakeTrust) DeleteAnchor(name string) (bool, error) {
	if err := f.step("DeleteAnchor"); err != nil {
		return false, err
	}
	_, held := f.anchors[name]
	delete(f.anchors, name)
	return held, nil
}

func (f *fakeTrust) Anchors() ([]string, error) { return slices.Sorted(maps.Keys(f.anchors)), nil }

func (f *fakeTrust) Trusted() ([][]byte, error) { return f.bundle, nil }

func (f *fakeTrust) Rebuild(context.Context) error {
	if err := f.step("Rebuild"); err != nil {
		return err
	}
	f.rebuilds++
	if f.ignores {
		return nil
	}
	f.bundle = nil
	for _, name := range slices.Sorted(maps.Keys(f.anchors)) {
		block, _ := pem.Decode(f.anchors[name])
		f.bundle = append(f.bundle, block.Bytes)
	}
	return nil
}

// state renders everything the fake holds, to compare before and after a request.
func (f *fakeSystem) state() string {
	links, _ := f.Links(context.Background())
	return fmt.Sprintf("links %+v\nroutes %+v\nsecured %v\nup %v\nrouting %+v\nguarded %v", links, f.routes, f.secured, f.up, f.routing, f.guarded)
}

func (f *fakeSystem) step(ctx context.Context, change string) error {
	if f.before == nil {
		return nil
	}
	return f.before(ctx, change)
}

func newFakeSystem() *fakeSystem {
	return &fakeSystem{
		links:    map[string]*iproute.Link{},
		routes:   []iproute.Route{{Dst: netip.MustParsePrefix("0.0.0.0/0"), Dev: "eth0"}, {Dst: netip.MustParsePrefix("192.168.1.0/24"), Dev: "eth0"}},
		secured:  map[string]bool{},
		up:       map[string]bool{},
		insecure: map[string]bool{},
		routing:  map[string]fakeRouting{},
		trust:    &fakeTrust{anchors: map[string][]byte{}},
	}
}

func (f *fakeSystem) TrustStore(context.Context) (TrustStore, error) {
	if f.trust == nil {
		return nil, fail(protocol.CodeUnsupported, "this workstation's system trust store is not one the daemon handles")
	}
	return f.trust, nil
}

func (f *fakeSystem) Links(context.Context) ([]iproute.Link, error) {
	var links []iproute.Link
	for _, name := range slices.Sorted(maps.Keys(f.links)) {
		link := *f.links[name]
		link.Addresses = slices.Clone(link.Addresses)
		links = append(links, link)
	}
	return links, nil
}

func (f *fakeSystem) Routes(context.Context) ([]iproute.Route, error) {
	return slices.Clone(f.routes), nil
}

func (f *fakeSystem) AddLink(ctx context.Context, name, alias string, _ *os.File) error {
	if err := f.step(ctx, "AddLink"); err != nil {
		return err
	}
	if f.links[name] != nil {
		return fmt.Errorf("the interface %s exists", name)
	}
	f.links[name] = &iproute.Link{Name: name, Kind: "veth", Alias: alias}
	return nil
}

func (f *fakeSystem) SecureLink(ctx context.Context, name string) error {
	if err := f.step(ctx, "SecureLink"); err != nil {
		return err
	}
	f.secured[name] = true
	return nil
}

func (f *fakeSystem) BringUp(ctx context.Context, name, _ string) error {
	if err := f.step(ctx, "BringUp"); err != nil {
		return err
	}
	f.up[name] = true
	if !f.secured[name] || !f.guarded {
		f.insecure[name] = true
	}
	return nil
}

// DeleteLink takes the link's routes and names with it, as the kernel and systemd-resolved do.
func (f *fakeSystem) DeleteLink(ctx context.Context, name string) error {
	if err := f.step(ctx, "DeleteLink"); err != nil {
		return err
	}
	if f.links[name] == nil {
		return fmt.Errorf("no interface %s", name)
	}
	delete(f.links, name)
	delete(f.secured, name)
	delete(f.up, name)
	delete(f.routing, name)
	f.routes = slices.DeleteFunc(f.routes, func(r iproute.Route) bool { return r.Dev == name })
	return nil
}

func (f *fakeSystem) AddAddress(ctx context.Context, link string, address netip.Prefix) error {
	if err := f.step(ctx, "AddAddress"); err != nil {
		return err
	}
	f.links[link].Addresses = append(f.links[link].Addresses, address)
	f.routes = append(f.routes, iproute.Route{Dst: address.Masked(), Dev: link})
	return nil
}

func (f *fakeSystem) AddRoute(ctx context.Context, link string, to netip.Prefix, via netip.Addr) error {
	if err := f.step(ctx, "AddRoute"); err != nil {
		return err
	}
	f.routes = append(f.routes, iproute.Route{Dst: to, Via: via, Dev: link})
	return nil
}

func (f *fakeSystem) DeleteRoute(ctx context.Context, link string, to netip.Prefix) error {
	if err := f.step(ctx, "DeleteRoute"); err != nil {
		return err
	}
	f.routes = slices.DeleteFunc(f.routes, func(r iproute.Route) bool { return r.Dev == link && r.Dst == to })
	return nil
}

func (f *fakeSystem) StopForwarding(ctx context.Context) error {
	if err := f.step(ctx, "StopForwarding"); err != nil {
		return err
	}
	f.guarded = true
	return nil
}

func (f *fakeSystem) RemoveForwardRules(ctx context.Context) error {
	if err := f.step(ctx, "RemoveForwardRules"); err != nil {
		return err
	}
	f.guarded = false
	return nil
}

func (f *fakeSystem) SetDomainRouting(ctx context.Context, link string, resolver netip.AddrPort, domain string) error {
	if err := f.step(ctx, "SetDomainRouting"); err != nil {
		return err
	}
	f.routing[link] = fakeRouting{resolver: resolver, domain: domain}
	return nil
}

// led are the subnets the workstation sends through a link's other end.
func (f *fakeSystem) led(link string) []string {
	var subnets []string
	for _, route := range f.routes {
		if route.Dev == link && route.Via.IsValid() {
			subnets = append(subnets, route.Dst.String())
		}
	}
	slices.Sort(subnets)
	return subnets
}

func prefixes(values ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(values))
	for i, value := range values {
		out[i] = netip.MustParsePrefix(value)
	}
	return out
}

// wantError checks a failure's code and that its message holds a reason.
func wantError(t *testing.T, err error, code protocol.ErrorCode, reason string) {
	t.Helper()
	var failure *protocol.Error
	if !errors.As(err, &failure) {
		t.Fatalf("got %v, want a %s error", err, code)
	}
	if failure.Code != code || !strings.Contains(failure.Message, reason) {
		t.Fatalf("got %s %q, want %s with %q", failure.Code, failure.Message, code, reason)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
