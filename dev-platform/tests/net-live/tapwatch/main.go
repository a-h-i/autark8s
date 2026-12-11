// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command tapwatch stands at the far end of a tap as a host with an IPv4 address: it answers ARP for it and prints
// "<tcp|udp> <source>:<port>" once for each TCP SYN and UDP datagram sent to it. Usage: tapwatch <tap> <IPv4>.
package main

import (
	"encoding/binary"
	"fmt"
	"log"
	"net/netip"
	"os"
	"syscall"
	"unsafe"
)

var mac = []byte{0x02, 0xa8, 0x00, 0x00, 0x00, 0x01}

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: tapwatch <tap> <IPv4>")
	}
	own, err := netip.ParseAddr(os.Args[2])
	if err != nil || !own.Is4() {
		log.Fatalf("%s: not an IPv4 address", os.Args[2])
	}
	tap := open(os.Args[1])
	seen := map[string]bool{}
	frame := make([]byte, 65536)
	for {
		n, err := tap.Read(frame)
		if err != nil {
			log.Fatal(err)
		}
		if n < 14 {
			continue
		}
		switch binary.BigEndian.Uint16(frame[12:14]) {
		case 0x0806:
			if reply := arpReply(frame[:n], own); reply != nil {
				if _, err := tap.Write(reply); err != nil {
					log.Fatal(err)
				}
			}
		case 0x0800:
			if line := source(frame[14:n], own); line != "" && !seen[line] {
				seen[line] = true
				fmt.Println(line)
			}
		}
	}
}

// open attaches to a tap that exists, as QEMU does, without the packet information header.
func open(name string) *os.File {
	fd, err := syscall.Open("/dev/net/tun", syscall.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		log.Fatal(err)
	}
	var request [40]byte
	copy(request[:syscall.IFNAMSIZ-1], name)
	binary.NativeEndian.PutUint16(request[syscall.IFNAMSIZ:], syscall.IFF_TAP|syscall.IFF_NO_PI)
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.TUNSETIFF, uintptr(unsafe.Pointer(&request[0]))); errno != 0 {
		log.Fatalf("attach to tap %s: %v", name, errno)
	}
	return os.NewFile(uintptr(fd), name)
}

// arpReply answers an ARP request for the address, or is nil.
func arpReply(frame []byte, own netip.Addr) []byte {
	if len(frame) < 42 || binary.BigEndian.Uint16(frame[20:22]) != 1 || netip.AddrFrom4([4]byte(frame[38:42])) != own {
		return nil
	}
	reply := make([]byte, 42)
	copy(reply[0:6], frame[22:28])
	copy(reply[6:12], mac)
	copy(reply[12:22], []byte{0x08, 0x06, 0, 1, 0x08, 0x00, 6, 4, 0, 2})
	copy(reply[22:28], mac)
	copy(reply[28:32], frame[38:42])
	copy(reply[32:42], frame[22:32])
	return reply
}

// source names the protocol and source of a TCP SYN or a UDP datagram to the address, or is empty.
func source(packet []byte, own netip.Addr) string {
	if len(packet) < 20 || packet[0]>>4 != 4 || netip.AddrFrom4([4]byte(packet[16:20])) != own {
		return ""
	}
	header := int(packet[0]&0x0f) * 4
	if len(packet) < header+14 {
		return ""
	}
	from := netip.AddrPortFrom(netip.AddrFrom4([4]byte(packet[12:16])), binary.BigEndian.Uint16(packet[header:]))
	switch packet[9] {
	case syscall.IPPROTO_TCP:
		if flags := packet[header+13]; flags&0x12 == 0x02 {
			return "tcp " + from.String()
		}
	case syscall.IPPROTO_UDP:
		return "udp " + from.String()
	}
	return ""
}
