// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package netd

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// A vm is the far end of a tap: it writes Ethernet frames into the tap and reads what the bridge sends out of it.
type vm struct {
	t    *testing.T
	file *os.File
	mac  net.HardwareAddr
}

// openTap attaches to a tap that exists, as QEMU does, without the virtio header.
func openTap(t *testing.T, name string, mac string) *vm {
	t.Helper()
	fd, err := syscall.Open("/dev/net/tun", syscall.O_RDWR|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	must(t, err)
	var request [40]byte
	copy(request[:syscall.IFNAMSIZ-1], name)
	binary.NativeEndian.PutUint16(request[syscall.IFNAMSIZ:], syscall.IFF_TAP|syscall.IFF_NO_PI)
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.TUNSETIFF, uintptr(unsafe.Pointer(&request[0]))); errno != 0 {
		t.Fatalf("attach to tap %s: %v", name, errno)
	}
	file := os.NewFile(uintptr(fd), name)
	t.Cleanup(func() { file.Close() })
	hw, err := net.ParseMAC(mac)
	must(t, err)
	return &vm{t: t, file: file, mac: hw}
}

// send writes one frame from this VM to a MAC address.
func (v *vm) send(to net.HardwareAddr, packet packet) {
	v.t.Helper()
	frame := append(append(append([]byte{}, to...), v.mac...), packet.frame()...)
	if _, err := v.file.Write(frame); err != nil {
		v.t.Fatalf("write to %s: %v", v.file.Name(), err)
	}
}

// receive waits a second for a frame that carries the mark, and returns its source address.
func (v *vm) receive(mark string) (netip.Addr, bool) {
	v.t.Helper()
	must(v.t, v.file.SetReadDeadline(time.Now().Add(time.Second)))
	buf := make([]byte, 2048)
	for {
		n, err := v.file.Read(buf)
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return netip.Addr{}, false
		}
		must(v.t, err)
		frame := buf[:n]
		if len(frame) < 14 || !bytes.Contains(frame, []byte(mark)) {
			continue
		}
		switch binary.BigEndian.Uint16(frame[12:14]) {
		case 0x0800:
			source, _ := netip.AddrFromSlice(frame[14+12 : 14+16])
			return source, true
		case 0x86dd:
			source, _ := netip.AddrFromSlice(frame[14+8 : 14+24])
			return source, true
		}
	}
}

// A packet is an IPv4 datagram to UDP port 9, or an IPv6 packet with no next header, carrying a mark.
type packet struct {
	src, dst netip.Addr
	mark     string
}

func (p packet) frame() []byte {
	payload := []byte(p.mark)
	if p.src.Is6() {
		header := make([]byte, 40)
		header[0] = 0x60
		binary.BigEndian.PutUint16(header[4:], uint16(len(payload)))
		header[6], header[7] = 59, 64
		copy(header[8:], p.src.AsSlice())
		copy(header[24:], p.dst.AsSlice())
		return append(append([]byte{0x86, 0xdd}, header...), payload...)
	}
	udp := make([]byte, 8)
	binary.BigEndian.PutUint16(udp[0:], 9)
	binary.BigEndian.PutUint16(udp[2:], 9)
	binary.BigEndian.PutUint16(udp[4:], uint16(8+len(payload)))
	header := make([]byte, 20)
	header[0] = 0x45
	binary.BigEndian.PutUint16(header[2:], uint16(20+len(udp)+len(payload)))
	header[8], header[9] = 64, 17
	copy(header[12:], p.src.AsSlice())
	copy(header[16:], p.dst.AsSlice())
	var sum uint32
	for i := 0; i < 20; i += 2 {
		sum += uint32(binary.BigEndian.Uint16(header[i:]))
	}
	for sum > 0xffff {
		sum = sum>>16 + sum&0xffff
	}
	binary.BigEndian.PutUint16(header[10:], ^uint16(sum))
	return append(append(append([]byte{0x08, 0x00}, header...), udp...), payload...)
}

func addr(s string) netip.Addr { return netip.MustParseAddr(s) }

// brNetfilter says whether the bridge hands its frames to the IPv4 and IPv6 hooks in this namespace, and makes it so when the module is loaded.
func brNetfilter(t *testing.T) bool {
	t.Helper()
	loaded := true
	for _, family := range []string{"iptables", "ip6tables"} {
		path := "/proc/sys/net/bridge/bridge-nf-call-" + family
		if _, err := os.Stat(path); err != nil {
			loaded = false
			continue
		}
		must(t, os.WriteFile(path, []byte("1\n"), 0o644))
	}
	return loaded
}

// TestTheBridgeSwitchesWhatTheRulesWouldDropWhenRouted sends frames through a network's taps on the kernel of a private namespace.
func TestTheBridgeSwitchesWhatTheRulesWouldDropWhenRouted(t *testing.T) {
	if !inNamespace(t) {
		return
	}
	if brNetfilter(t) {
		t.Log("br_netfilter is loaded: the bridge's frames pass the IPv4 and IPv6 hooks")
	} else {
		t.Log("br_netfilter is not loaded: the bridge's frames pass no IPv4 or IPv6 hook, so this shows nothing about it")
	}

	ctx := context.Background()
	forwarding := "/proc/sys/net/ipv4/ip_forward"
	must(t, os.WriteFile(forwarding, []byte("1\n"), 0o644))
	must(t, os.WriteFile("/proc/sys/net/ipv6/conf/all/forwarding", []byte("1\n"), 0o644))
	sys := &Linux{Exec: namespaceExec, UFWConfig: t.TempDir() + "/ufw.conf", ForwardingFile: forwarding}
	m := NewManager(sys)
	tool := func(args ...string) {
		t.Helper()
		_, err := RunTool(ctx, "", args[0], args[1:]...)
		must(t, err)
	}

	_, err := m.CreateNetwork(ctx, 0, 0, networkSpec("198.51.100.1/24"))
	must(t, err)
	for _, host := range []int{1, 2} {
		_, err = m.CreateUplink(ctx, 0, host, 0)
		must(t, err)
	}
	h1 := openTap(t, "a8s0-h1", "02:00:00:00:00:01")
	h2 := openTap(t, "a8s0-h2", "02:00:00:00:00:02")

	// The internet is a tap of the test's own, with an address of each family and a default route through it.
	tool("ip", "tuntap", "add", "dev", "net0", "mode", "tap", "user", "0")
	tool("ip", "address", "add", "203.0.113.1/24", "dev", "net0")
	tool("ip", "address", "add", "2001:db8:e::1/64", "dev", "net0", "nodad")
	tool("ip", "link", "set", "dev", "net0", "up")
	internet := openTap(t, "net0", "02:00:00:00:01:00")
	tool("ip", "neighbour", "replace", "203.0.113.10", "lladdr", internet.mac.String(), "dev", "net0", "nud", "permanent")
	tool("ip", "neighbour", "replace", "2001:db8:e::10", "lladdr", internet.mac.String(), "dev", "net0", "nud", "permanent")
	tool("ip", "route", "add", "default", "via", "203.0.113.10", "dev", "net0")
	tool("ip", "-6", "route", "add", "default", "via", "2001:db8:e::10", "dev", "net0")
	// The network has no IPv6 range; this one is the test's, so that IPv6 can be routed toward the network.
	tool("ip", "address", "add", "2001:db8:a::1/64", "dev", "a8s0", "nodad")
	tool("ip", "neighbour", "replace", "2001:db8:a::10", "lladdr", h1.mac.String(), "dev", "a8s0", "nud", "permanent")

	bridge := netMAC(t, "a8s0")
	broadcast := net.HardwareAddr{0xff, 0xff, 0xff, 0xff, 0xff, 0xff}
	time.Sleep(200 * time.Millisecond)

	switched := []struct {
		what   string
		to     net.HardwareAddr
		packet packet
	}{
		{"a pod address to a pod address", h2.mac, packet{addr("10.244.1.1"), addr("10.244.2.1"), "switched-pod"}},
		{"a host's address to a pod address", h2.mac, packet{addr("198.51.100.10"), addr("10.244.2.1"), "switched-to-pod"}},
		{"a DHCP client's broadcast", broadcast, packet{addr("0.0.0.0"), addr("255.255.255.255"), "switched-dhcp"}},
		{"IPv6 link-local", h2.mac, packet{addr("fe80::1"), addr("fe80::2"), "switched-ipv6"}},
	}
	for _, c := range switched {
		h1.send(c.to, c.packet)
		source, ok := h2.receive(c.packet.mark)
		if !ok {
			t.Errorf("host 1 to host 2, %s: the bridge did not deliver it", c.what)
		} else if source != c.packet.src {
			t.Errorf("host 1 to host 2, %s: it arrived from %s", c.what, source)
		}
	}

	h1.send(bridge, packet{addr("198.51.100.10"), addr("203.0.113.10"), "routed-out"})
	if source, ok := internet.receive("routed-out"); !ok || source != addr("203.0.113.1") {
		t.Errorf("a host's packet to the internet arrived %v, from %s; want it from 203.0.113.1", ok, source)
	}
	h1.send(bridge, packet{addr("10.244.1.1"), addr("203.0.113.10"), "routed-forged"})
	if _, ok := internet.receive("routed-forged"); ok {
		t.Error("a host's packet to the internet with a source outside the network's ranges was forwarded")
	}
	internet.send(netMAC(t, "net0"), packet{addr("2001:db8:e::10"), addr("2001:db8:a::10"), "routed-ipv6-in"})
	if _, ok := h1.receive("routed-ipv6-in"); !ok {
		t.Error("IPv6 from the internet did not reach host 1, so the next check shows nothing")
	}
	h1.send(bridge, packet{addr("2001:db8:a::10"), addr("2001:db8:e::10"), "routed-ipv6-out"})
	if _, ok := internet.receive("routed-ipv6-out"); ok {
		t.Error("IPv6 from host 1 was forwarded")
	}

	listener, err := net.ListenUDP("udp4", &net.UDPAddr{Port: 9})
	must(t, err)
	defer listener.Close()
	for _, c := range []struct {
		source netip.Addr
		want   bool
	}{{addr("198.51.100.10"), true}, {addr("10.244.1.1"), false}} {
		mark := "to-workstation-" + c.source.String()
		h1.send(bridge, packet{c.source, addr("198.51.100.1"), mark})
		if got := delivered(t, listener, mark); got != c.want {
			t.Errorf("a host's packet to the workstation from %s was delivered %v, want %v", c.source, got, c.want)
		}
	}
}

func netMAC(t *testing.T, name string) net.HardwareAddr {
	t.Helper()
	iface, err := net.InterfaceByName(name)
	must(t, err)
	return iface.HardwareAddr
}

// delivered says whether a datagram with the mark reaches the socket within a second.
func delivered(t *testing.T, listener *net.UDPConn, mark string) bool {
	t.Helper()
	must(t, listener.SetReadDeadline(time.Now().Add(time.Second)))
	buf := make([]byte, 2048)
	for {
		n, _, err := listener.ReadFromUDP(buf)
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return false
		}
		must(t, err)
		if strings.Contains(string(buf[:n]), mark) {
			return true
		}
	}
}
