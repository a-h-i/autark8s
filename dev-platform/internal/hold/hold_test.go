// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hold

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/a-h-i/autark8s/dev-platform/internal/iproute"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

const namespaceVar = "AUTARK8S_DEV_HOLD_TEST_IN_NAMESPACE"

// inNamespace runs the test again as root of a private user and network namespace, and says whether this run is that one.
func inNamespace(t *testing.T) bool {
	t.Helper()
	if os.Getenv(namespaceVar) != "" {
		return true
	}
	unshare := []string{"--user", "--map-root-user", "--net"}
	probe := "ip link add name p type bridge vlan_filtering 1 && ip tuntap add dev pt mode tap user 0 && nft add table ip p && nft 'add chain ip p c { type filter hook forward priority 0; }' && nft add rule ip p c fib saddr oifname p drop"
	if out, err := exec.Command("unshare", append(unshare, "sh", "-c", probe)...).CombinedOutput(); err != nil {
		t.Skipf("this machine gives no private network namespace with bridges, taps and nftables: %v: %s", err, out)
	}
	cmd := exec.Command("unshare", append(unshare, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")...)
	cmd.Env = append(os.Environ(), namespaceVar+"=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("in the namespace: %v\n%s", err, out)
	}
	return false
}

// A tap is the far end of a tap device: it writes Ethernet frames into it and reads what the kernel sends out of it.
type tap struct {
	t    *testing.T
	file *os.File
	mac  net.HardwareAddr
}

func openTap(t *testing.T, name, mac string) *tap {
	t.Helper()
	fd, err := unix.Open("/dev/net/tun", unix.O_RDWR|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	must(t, err)
	request, err := unix.NewIfreq(name)
	must(t, err)
	request.SetUint16(unix.IFF_TAP | unix.IFF_NO_PI)
	must(t, unix.IoctlIfreq(fd, unix.TUNSETIFF, request))
	file := os.NewFile(uintptr(fd), name)
	t.Cleanup(func() { file.Close() })
	hardware, err := net.ParseMAC(mac)
	must(t, err)
	return &tap{t, file, hardware}
}

// send writes an IPv4 datagram from UDP port 40000 to port 9 that carries the mark.
func (v *tap) send(to net.HardwareAddr, src, dst, mark string) {
	v.t.Helper()
	packet := make([]byte, 28, 28+len(mark))
	packet[0], packet[8], packet[9] = 0x45, 64, unix.IPPROTO_UDP
	binary.BigEndian.PutUint16(packet[2:], uint16(28+len(mark)))
	copy(packet[12:], netip.MustParseAddr(src).AsSlice())
	copy(packet[16:], netip.MustParseAddr(dst).AsSlice())
	var sum uint32
	for i := 0; i < 20; i += 2 {
		sum += uint32(binary.BigEndian.Uint16(packet[i:]))
	}
	for sum > 0xffff {
		sum = sum>>16 + sum&0xffff
	}
	binary.BigEndian.PutUint16(packet[10:], ^uint16(sum))
	binary.BigEndian.PutUint16(packet[20:], 40000)
	binary.BigEndian.PutUint16(packet[22:], 9)
	binary.BigEndian.PutUint16(packet[24:], uint16(8+len(mark)))
	frame := append(append(append([]byte{}, to...), v.mac...), 0x08, 0x00)
	_, err := v.file.Write(append(append(frame, packet...), mark...))
	must(v.t, err)
}

// receives says whether a frame from the source address that carries the mark arrives within a second.
func (v *tap) receives(src, mark string) bool {
	v.t.Helper()
	must(v.t, v.file.SetReadDeadline(time.Now().Add(time.Second)))
	source, buffer := netip.MustParseAddr(src).AsSlice(), make([]byte, 2048)
	for {
		n, err := v.file.Read(buffer)
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return false
		}
		must(v.t, err)
		frame := buffer[:n]
		if n > 34 && binary.BigEndian.Uint16(frame[12:]) == 0x8100 {
			frame = frame[4:]
		}
		// An ICMP refusal quotes the packet, but comes from the refuser's own address.
		if len(frame) > 34 && bytes.Equal(frame[26:30], source) && bytes.Contains(frame, []byte(mark)) {
			return true
		}
	}
}

// rpFilter reads the reverse-path filter's setting of all interfaces, or of one, in this thread's network namespace.
func rpFilter(t *testing.T, iface string) string {
	t.Helper()
	value, err := os.ReadFile("/proc/sys/net/ipv4/conf/" + iface + "/rp_filter")
	must(t, err)
	return strings.TrimSpace(string(value))
}

// TestANamespaceFiltersByReversePathLooselyWhereItTookStrictDefaults starts from the defaults a new network namespace
// takes from AlmaLinux's workstation, which filter strictly.
func TestANamespaceFiltersByReversePathLooselyWhereItTookStrictDefaults(t *testing.T) {
	if !inNamespace(t) {
		return
	}
	runtime.LockOSThread()
	must(t, unix.Unshare(unix.CLONE_NEWNET))
	for _, iface := range []string{"default", "lo"} {
		must(t, os.WriteFile("/proc/sys/net/ipv4/conf/"+iface+"/rp_filter", []byte("1"), 0))
	}
	must(t, setUp())
	if out, err := exec.Command("ip", "link", "add", "name", "br0", "type", "bridge").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, iface := range []string{"lo", "br0"} {
		if got := max(rpFilter(t, "all"), rpFilter(t, iface)); got != "2" {
			t.Errorf("%s filters by reverse path at %s, not loosely", iface, got)
		}
	}
}

// TestTheRulesOnWhatAServerSends sends frames through a namespace's bridge on the kernel of a private namespace.
func TestTheRulesOnWhatAServerSends(t *testing.T) {
	if !inNamespace(t) {
		return
	}
	ctx := context.Background()
	for path, value := range map[string]string{"ip_forward": "1", "conf/all/rp_filter": "0", "conf/default/rp_filter": "0"} {
		must(t, os.WriteFile("/proc/sys/net/ipv4/"+path, []byte(value), 0))
	}
	run := func(line string) {
		t.Helper()
		words := strings.Fields(line)
		_, err := iproute.RunTool(ctx, "", words[0], words[1:]...)
		must(t, err)
	}
	load := func(workstation ...string) {
		t.Helper()
		var addresses []netip.Addr
		for _, address := range workstation {
			addresses = append(addresses, netip.MustParseAddr(address))
		}
		_, err := iproute.RunTool(ctx, rules(addresses), "nft", "-f", "-")
		must(t, err)
	}

	tools, bridge, vlan := iproute.Tools{Exec: iproute.RunTool}, protocol.InsideBridge, protocol.VLANName(4000)
	must(t, tools.AddBridge(ctx, bridge))
	must(t, tools.AddBridgeVLAN(ctx, bridge, 4000))
	must(t, tools.AddVLAN(ctx, vlan, bridge, 4000))
	for _, name := range []string{"h1", "h2", "h3"} {
		must(t, tools.AddTap(ctx, name, 0))
		must(t, tools.BringUp(ctx, name, bridge))
	}
	must(t, tools.AddPortVLAN(ctx, "h3", 4000))
	must(t, tools.AddTap(ctx, "h4", 0))
	must(t, tools.BringUp(ctx, "h4", ""))
	for _, name := range []string{protocol.InsideLink, protocol.InsideInternet} {
		must(t, tools.AddTap(ctx, name, 0))
		must(t, tools.BringUp(ctx, name, ""))
	}
	for link, address := range map[string]string{bridge: "198.51.100.1/24", vlan: "192.0.2.1/29", protocol.InsideLink: "10.9.0.2/30", "internet": "203.0.113.1/24"} {
		must(t, tools.AddAddress(ctx, link, netip.MustParsePrefix(address)))
	}
	h1 := openTap(t, "h1", "02:00:00:00:00:01")
	h2 := openTap(t, "h2", "02:00:00:00:00:02")
	h3 := openTap(t, "h3", "02:00:00:00:00:03")
	unattached := openTap(t, "h4", "02:00:00:00:00:04")
	link := openTap(t, protocol.InsideLink, "02:00:00:00:01:00")
	internet := openTap(t, "internet", "02:00:00:00:02:00")
	for _, n := range []struct {
		address, link string
		far           *tap
	}{
		{"198.51.100.11", bridge, h1}, {"192.0.2.3", vlan, h3}, {"10.9.0.1", protocol.InsideLink, link},
		{"203.0.113.10", "internet", internet}, {"203.0.113.77", "internet", internet}, {"203.0.113.78", "internet", internet},
	} {
		run("ip neighbour replace " + n.address + " lladdr " + n.far.mac.String() + " dev " + n.link + " nud permanent")
	}
	run("ip route add default via 203.0.113.10 dev internet")
	gateway, err := net.InterfaceByName(bridge)
	must(t, err)
	linkEnd, err := net.InterfaceByName(protocol.InsideLink)
	must(t, err)
	unattachedEnd, err := net.InterfaceByName("h4")
	must(t, err)
	time.Sleep(200 * time.Millisecond)

	const own, foreign = "198.51.100.11", "10.244.1.1"
	cases := []struct {
		what     string
		from, to *tap
		mac      net.HardwareAddr
		src, dst string
		passes   bool
	}{
		{"to the internet", h1, internet, gateway.HardwareAddr, own, "203.0.113.10", true},
		{"to a vSwitch", h1, h3, gateway.HardwareAddr, own, "192.0.2.3", true},
		{"from a pod to another server of the bridge", h1, h2, h2.mac, foreign, "10.244.2.1", true},
		{"from the workstation to a server", link, h1, linkEnd.HardwareAddr, "10.9.0.1", own, true},
		{"to the workstation through the link", h1, link, gateway.HardwareAddr, own, "10.9.0.1", false},
		{"to an address the workstation holds", h1, internet, gateway.HardwareAddr, own, "203.0.113.77", false},
		{"to the workstation through the link, from a tap that is no port of the bridge", unattached, link, unattachedEnd.HardwareAddr, own, "10.9.0.1", false},
		{"to a link-local address", h1, internet, gateway.HardwareAddr, own, "169.254.169.254", false},
		{"from a foreign source to the internet", h1, internet, gateway.HardwareAddr, foreign, "203.0.113.10", false},
		{"from a foreign source to a vSwitch", h1, h3, gateway.HardwareAddr, foreign, "192.0.2.3", false},
	}
	load("203.0.113.77")
	for i, c := range cases {
		mark := "with-rules-" + string(rune('a'+i))
		c.from.send(c.mac, c.src, c.dst, mark)
		if got := c.to.receives(c.src, mark); got != c.passes {
			t.Errorf("%s: arrived %v, want %v", c.what, got, c.passes)
		}
	}

	// The workstation's address changes: the rules are replaced whole.
	load("203.0.113.78")
	for dst, passes := range map[string]bool{"203.0.113.77": true, "203.0.113.78": false} {
		h1.send(gateway.HardwareAddr, own, dst, "changed-"+dst)
		if got := internet.receives(own, "changed-"+dst); got != passes {
			t.Errorf("after the workstation moved to 203.0.113.78, to %s: arrived %v, want %v", dst, got, passes)
		}
	}

	// Without the rules all of it arrives, so what did not arrive above was the rules' doing.
	run("nft delete table ip autark8s_dev")
	for i, c := range cases {
		mark := "without-rules-" + string(rune('a'+i))
		c.from.send(c.mac, c.src, c.dst, mark)
		if !c.to.receives(c.src, mark) {
			t.Errorf("%s, without the rules: it did not arrive, so the check with them shows nothing", c.what)
		}
	}
}
