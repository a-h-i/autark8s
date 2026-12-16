// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package netd

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/dev-platform/internal/iproute"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

const (
	testUID  = uint32(1000)
	otherUID = uint32(1001)
)

// linkSpec asks for a link to gateways, with the DNS service on the first.
func linkSpec(gateways ...string) protocol.LinkSpec {
	parsed := prefixes(gateways...)
	return protocol.LinkSpec{Gateways: parsed, Resolver: netip.AddrPortFrom(parsed[0].Addr(), 10053)}
}

// mine is a network namespace of testUID's, with an inode.
func mine(inode uint64) NetNS { return NetNS{Inode: inode, Owner: testUID} }

func TestALinkLeadsToItsNamespacesSubnetsAndSendsItsNames(t *testing.T) {
	sys := newFakeSystem()
	link, err := NewManager(sys).MakeLink(context.Background(), testUID, "dev", mine(7), linkSpec("198.51.100.1/24", "203.0.113.1/26"))
	must(t, err)
	want := protocol.Link{Namespace: "dev", Name: "a8s0", Workstation: netip.MustParsePrefix("198.18.0.1/30"),
		Inside: netip.MustParsePrefix("198.18.0.2/30"), Suffix: "dev.u1000.autark8s.internal"}
	if link != want {
		t.Errorf("the link is %+v, want %+v", link, want)
	}
	if got := sys.led("a8s0"); !reflect.DeepEqual(got, []string{"198.51.100.0/24", "203.0.113.0/26"}) {
		t.Errorf("the link leads to %v", got)
	}
	if got := sys.routing["a8s0"]; got != (fakeRouting{netip.MustParseAddrPort("198.51.100.1:10053"), want.Suffix}) {
		t.Errorf("the link's names go to %+v", got)
	}
	if !sys.up["a8s0"] || sys.insecure["a8s0"] {
		t.Errorf("up %v, up before it was secured %v", sys.up, sys.insecure)
	}
}

func TestARepeatedRequestSetsTheGatewaysAndTheResolver(t *testing.T) {
	sys, ctx := newFakeSystem(), context.Background()
	m := NewManager(sys)
	first, err := m.MakeLink(ctx, testUID, "dev", mine(7), linkSpec("198.51.100.1/24", "203.0.113.1/26"))
	must(t, err)
	before := sys.state()
	_, err = m.MakeLink(ctx, testUID, "dev", mine(7), linkSpec("198.51.100.1/24", "203.0.113.1/26"))
	must(t, err)
	if after := sys.state(); after != before {
		t.Errorf("the same request changed\n%s\nto\n%s", before, after)
	}
	second, err := m.MakeLink(ctx, testUID, "dev", mine(7), linkSpec("192.0.2.1/28", "198.51.100.1/24"))
	must(t, err)
	if second != first {
		t.Errorf("the link became %+v, from %+v", second, first)
	}
	if got := sys.led("a8s0"); !reflect.DeepEqual(got, []string{"192.0.2.0/28", "198.51.100.0/24"}) {
		t.Errorf("the link leads to %v", got)
	}
	if got := sys.routing["a8s0"].resolver; got != netip.MustParseAddrPort("192.0.2.1:10053") {
		t.Errorf("the names go to %s", got)
	}
}

func TestANewNetworkNamespaceReplacesTheLinkToTheLast(t *testing.T) {
	sys, ctx := newFakeSystem(), context.Background()
	m := NewManager(sys)
	for _, inode := range []uint64{7, 8} {
		_, err := m.MakeLink(ctx, testUID, "dev", mine(inode), linkSpec("198.51.100.1/24"))
		must(t, err)
	}
	if len(sys.links) != 1 {
		t.Fatalf("the links are %v", sys.state())
	}
	for _, link := range sys.links {
		if owner, _ := protocol.ParseLinkAlias(link.Alias); owner.NetNS != 8 {
			t.Errorf("the link is to the network namespace %d", owner.NetNS)
		}
	}
}

func TestLinksAreApartByUserAndByNamespace(t *testing.T) {
	sys, ctx := newFakeSystem(), context.Background()
	m := NewManager(sys)
	for i, of := range []struct {
		uid       uint32
		namespace string
	}{{testUID, "dev"}, {testUID, "lab"}, {otherUID, "dev"}} {
		link, err := m.MakeLink(ctx, of.uid, of.namespace, NetNS{Inode: uint64(i), Owner: of.uid}, linkSpec(fmt.Sprintf("10.0.%d.1/24", i)))
		must(t, err)
		if link.Name != fmt.Sprintf("a8s%d", i) || link.Workstation.Addr() != netip.MustParseAddr(fmt.Sprintf("198.18.0.%d", 4*i+1)) {
			t.Errorf("link %d is %+v", i, link)
		}
	}
	must(t, m.RemoveLink(ctx, otherUID, "lab"))
	if len(sys.links) != 3 {
		t.Errorf("another user's removal left %s", sys.state())
	}
	must(t, m.RemoveLink(ctx, otherUID, "dev"))
	must(t, m.RemoveLink(ctx, otherUID, "dev"))
	if sys.links["a8s2"] != nil || sys.links["a8s0"] == nil || sys.links["a8s1"] == nil {
		t.Errorf("after one's removal: %s", sys.state())
	}
	if len(sys.led("a8s2")) != 0 || sys.routing["a8s2"].domain != "" {
		t.Errorf("the removed link leaves %s", sys.state())
	}
}

func TestARefusedLinkChangesNothing(t *testing.T) {
	many := make([]string, protocol.MaxLinkGateways+1)
	for i := range many {
		many[i] = fmt.Sprintf("10.%d.%d.1/30", i/256, i%256)
	}
	resolver := func(at string) protocol.LinkSpec {
		spec := linkSpec("198.51.100.1/24")
		spec.Resolver = netip.MustParseAddrPort(at)
		return spec
	}
	cases := []struct {
		name, namespace string
		netns           NetNS
		spec            protocol.LinkSpec
		code            protocol.ErrorCode
		reason          string
	}{
		{"another user's network namespace", "dev", NetNS{Inode: 9, Owner: otherUID}, linkSpec("198.51.100.1/24"), protocol.CodeRefused, "not one of yours"},
		{"the workstation's, which root owns", "dev", NetNS{Inode: 9}, linkSpec("198.51.100.1/24"), protocol.CodeRefused, "not one of yours"},
		{"a name of two labels", "dev.u1001", mine(9), linkSpec("198.51.100.1/24"), protocol.CodeInvalid, "not a namespace's name"},
		{"no name", "", mine(9), linkSpec("198.51.100.1/24"), protocol.CodeInvalid, "not a namespace's name"},
		{"no gateway", "dev", mine(9), protocol.LinkSpec{}, protocol.CodeInvalid, "1 to 256 gateways"},
		{"too many gateways", "dev", mine(9), linkSpec(many...), protocol.CodeInvalid, "1 to 256 gateways"},
		{"a public range", "dev", mine(9), linkSpec("8.8.8.1/24"), protocol.CodeRefused, "outside the private and documentation ranges"},
		{"every address", "dev", mine(9), linkSpec("0.0.0.1/0"), protocol.CodeRefused, "outside the private and documentation ranges"},
		{"a range wider than /20", "dev", mine(9), linkSpec("10.0.0.1/19"), protocol.CodeRefused, "/20 or longer"},
		{"a range narrower than /30", "dev", mine(9), linkSpec("10.0.0.1/31"), protocol.CodeInvalid, "/30 or shorter"},
		{"the subnet's own address", "dev", mine(9), linkSpec("10.0.0.0/24"), protocol.CodeInvalid, "network or broadcast address"},
		{"IPv6", "dev", mine(9), linkSpec("fd00::1/64"), protocol.CodeInvalid, "an IPv4 address"},
		{"gateways that overlap", "dev", mine(9), linkSpec("10.0.0.1/24", "10.0.0.129/25"), protocol.CodeInvalid, "overlap"},
		{"a range of the workstation's network", "dev", mine(9), linkSpec("192.168.1.1/25"), protocol.CodeConflict, "overlaps the route 192.168.1.0/24 on eth0"},
		{"a range of another namespace", "dev", mine(9), linkSpec("10.9.0.129/25"), protocol.CodeConflict, "overlaps the route 10.9.0.0/24 on a8s0"},
		{"a resolver elsewhere", "dev", mine(9), resolver("192.168.1.1:53"), protocol.CodeRefused, "not one of the request's gateways"},
		{"a resolver beside the gateway", "dev", mine(9), resolver("198.51.100.2:53"), protocol.CodeRefused, "not one of the request's gateways"},
		{"a resolver without a port", "dev", mine(9), resolver("198.51.100.1:0"), protocol.CodeInvalid, "an address and a port"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sys := newFakeSystem()
			m := NewManager(sys)
			_, err := m.MakeLink(context.Background(), otherUID, "lab", NetNS{Inode: 3, Owner: otherUID}, linkSpec("10.9.0.1/24"))
			must(t, err)
			before := sys.state()
			_, err = m.MakeLink(context.Background(), testUID, c.namespace, c.netns, c.spec)
			wantError(t, err, c.code, c.reason)
			if after := sys.state(); after != before {
				t.Errorf("it changed\n%s\nto\n%s", before, after)
			}
		})
	}
}

func TestAVPNsHalvesOfTheDefaultRouteAreNoOverlap(t *testing.T) {
	sys := newFakeSystem()
	for _, half := range []string{"0.0.0.0/1", "128.0.0.0/1"} {
		sys.routes = append(sys.routes, iproute.Route{Dst: netip.MustParsePrefix(half), Dev: "tun0"})
	}
	_, err := NewManager(sys).MakeLink(context.Background(), testUID, "dev", mine(7), linkSpec("198.51.100.1/24"))
	must(t, err)
}

func TestALinksAddressesKeepOffTheWorkstationsRoutes(t *testing.T) {
	sys := newFakeSystem()
	sys.routes = append(sys.routes, iproute.Route{Dst: netip.MustParsePrefix("198.18.0.0/16"), Dev: "tun0"})
	link, err := NewManager(sys).MakeLink(context.Background(), testUID, "dev", mine(7), linkSpec("198.51.100.1/24"))
	must(t, err)
	if link.Workstation != netip.MustParsePrefix("198.19.0.1/30") {
		t.Errorf("the link's address is %s", link.Workstation)
	}
	sys.routes = append(sys.routes, iproute.Route{Dst: netip.MustParsePrefix("198.18.0.0/15"), Dev: "tun1"})
	_, err = NewManager(sys).MakeLink(context.Background(), testUID, "lab", mine(8), linkSpec("10.0.0.1/24"))
	wantError(t, err, protocol.CodeConflict, "leave no /30")
}

func TestALinkTakesNoNameOfAnotherInterface(t *testing.T) {
	sys := newFakeSystem()
	sys.links["a8s0"] = &iproute.Link{Name: "a8s0", Kind: "bridge", Alias: "somebody's"}
	link, err := NewManager(sys).MakeLink(context.Background(), testUID, "dev", mine(7), linkSpec("198.51.100.1/24"))
	must(t, err)
	if link.Name != "a8s1" {
		t.Errorf("the link is %s", link.Name)
	}
	for number := range protocol.MaxLinks {
		name := protocol.LinkName(number)
		sys.links[name] = &iproute.Link{Name: name}
	}
	_, err = NewManager(sys).MakeLink(context.Background(), testUID, "lab", mine(8), linkSpec("10.0.0.1/24"))
	wantError(t, err, protocol.CodeConflict, "holds 100 links already")
}

func TestALinkThatCannotBeFinishedIsRemoved(t *testing.T) {
	for _, change := range []string{"AddLink", "SecureLink", "StopForwarding", "SetDomainRouting", "AddAddress", "BringUp", "AddRoute"} {
		sys := newFakeSystem()
		before := sys.state()
		sys.before = func(_ context.Context, at string) error {
			if at == change {
				return errors.New("no " + change)
			}
			return nil
		}
		_, err := NewManager(sys).MakeLink(context.Background(), testUID, "dev", mine(7), linkSpec("198.51.100.1/24"))
		if err == nil || !strings.Contains(err.Error(), "no "+change) {
			t.Errorf("%s: %v", change, err)
		}
		if after := sys.state(); after != before {
			t.Errorf("a link cut off at %s leaves\n%s", change, after)
		}
	}
}

func TestALinkADaemonWasKilledBeforeMarkingIsMadeAgain(t *testing.T) {
	sys := newFakeSystem()
	sys.links["a8s0"] = &iproute.Link{Name: "a8s0", Kind: "veth"}
	others := []iproute.Link{{Name: "a8s1", Kind: "veth", Alias: "somebody's"}, {Name: "a8s02", Kind: "veth"}, {Name: "a8sx", Kind: "veth"}, {Name: "a8s3", Kind: "dummy"}, {Name: "veth0", Kind: "veth"}}
	for _, other := range others {
		sys.links[other.Name] = &other
	}
	m := NewManager(sys)
	link, err := m.MakeLink(context.Background(), testUID, "dev", mine(7), linkSpec("198.51.100.1/24"))
	must(t, err)
	if link.Name != "a8s0" || sys.links["a8s0"].Alias == "" {
		t.Errorf("the link is %s on %s", link.Name, sys.state())
	}
	sys.links["a8s2"] = &iproute.Link{Name: "a8s2", Kind: "veth"}
	must(t, m.RemoveLink(context.Background(), testUID, "dev"))
	if len(sys.links) != len(others) {
		t.Errorf("after the removal: %s", sys.state())
	}
	for _, other := range others {
		if sys.links[other.Name] == nil {
			t.Errorf("%s, which is not the daemon's, was deleted", other.Name)
		}
	}
}

func TestTheRulesAgainstForwardingStayUntilTheLastLinkIsRemoved(t *testing.T) {
	sys, ctx := newFakeSystem(), context.Background()
	m := NewManager(sys)
	_, err := m.MakeLink(ctx, testUID, "dev", mine(7), linkSpec("198.51.100.1/24"))
	must(t, err)
	_, err = m.MakeLink(ctx, testUID, "lab", mine(8), linkSpec("10.0.0.1/24"))
	must(t, err)
	must(t, m.RemoveLink(ctx, testUID, "dev"))
	if !sys.guarded {
		t.Error("the rules went with the first link")
	}
	must(t, sys.DeleteLink(ctx, "a8s1")) // as the kernel does when the network namespace ends
	must(t, m.RemoveLink(ctx, testUID, "lab"))
	if sys.guarded {
		t.Error("the rules are left after the last link")
	}
}

func TestALinkADaemonWasKilledWhileMakingIsFinished(t *testing.T) {
	sys := newFakeSystem()
	sys.links["a8s0"] = &iproute.Link{Name: "a8s0", Kind: "veth", Alias: protocol.LinkOwner{UID: testUID, Namespace: "dev", NetNS: 7}.Alias()}
	link, err := NewManager(sys).MakeLink(context.Background(), testUID, "dev", mine(7), linkSpec("198.51.100.1/24"))
	must(t, err)
	if link.Name != "a8s0" || !link.Inside.IsValid() || !sys.secured["a8s0"] || len(sys.led("a8s0")) != 1 {
		t.Errorf("the link is %+v on %s", link, sys.state())
	}
}
