// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command dnsstub answers A queries for the names it is given, over UDP: dnsstub <address:port> <name>=<IPv4>...
package main

import (
	"encoding/binary"
	"log"
	"net"
	"net/netip"
	"os"
	"strings"
)

func main() {
	if len(os.Args) < 3 {
		log.Fatal("usage: dnsstub <address:port> <name>=<IPv4>...")
	}
	records := map[string]netip.Addr{}
	for _, arg := range os.Args[2:] {
		name, value, _ := strings.Cut(arg, "=")
		addr, err := netip.ParseAddr(value)
		if err != nil || !addr.Is4() {
			log.Fatalf("%s: not <name>=<IPv4>", arg)
		}
		records[strings.ToLower(name)] = addr
	}
	conn, err := net.ListenPacket("udp4", os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	query := make([]byte, 512)
	for {
		n, from, err := conn.ReadFrom(query)
		if err != nil {
			log.Fatal(err)
		}
		if reply := answer(query[:n], records); reply != nil {
			_, _ = conn.WriteTo(reply, from)
		}
	}
}

// answer builds the reply to one query: the address for a name it knows, no such name for any other.
func answer(query []byte, records map[string]netip.Addr) []byte {
	if len(query) < 12 || binary.BigEndian.Uint16(query[4:6]) != 1 {
		return nil
	}
	var labels []string
	end := 12
	for {
		if end >= len(query) {
			return nil
		}
		size := int(query[end])
		end++
		if size == 0 {
			break
		}
		if size > 63 || end+size > len(query) {
			return nil
		}
		labels = append(labels, string(query[end:end+size]))
		end += size
	}
	if end+4 > len(query) {
		return nil
	}
	queryType := binary.BigEndian.Uint16(query[end : end+2])
	end += 4
	addr, known := records[strings.ToLower(strings.Join(labels, "."))]

	reply := append([]byte{}, query[:end]...)
	// A response, authoritative, with the query's recursion-desired bit; then one question and no other section.
	reply[2] = 0x84 | query[2]&0x01
	reply[3] = 0
	copy(reply[6:12], []byte{0, 0, 0, 0, 0, 0})
	switch {
	case !known:
		reply[3] = 3
	case queryType == 1:
		reply[7] = 1
		ip := addr.As4()
		// The question's name by pointer, type A, class IN, a TTL of 5 seconds, four bytes of address.
		reply = append(reply, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 5, 0, 4)
		reply = append(reply, ip[:]...)
	}
	return reply
}
