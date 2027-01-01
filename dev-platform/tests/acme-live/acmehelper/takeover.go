// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/acme"
)

// soReusePort is Linux's SO_REUSEPORT, and ipFreebind its IP_FREEBIND, which the syscall package does not name.
const (
	soReusePort = 0xf
	ipFreebind  = 0xf
)

// impostor is a DNS server on every address it can get, which answers each TXT query with the value it holds.
type impostor struct {
	mu    sync.Mutex
	value string
	// bound counts the sockets it got, by protocol and address, and lookups are the challenges' names it was asked for.
	bound   map[string]int
	lookups []string
	// controls are the queries sent to show that it receives what comes to it; stolen are the DNS service's.
	controls, stolen int
}

// enter opens the network namespace of a process, which is what entering it begins with.
func enter(pid string) error {
	network, err := os.Open("/proc/" + pid + "/ns/net")
	if err != nil {
		return err
	}
	fmt.Println("opened", network.Name())
	return network.Close()
}

// bind listens on an address as any program does, over UDP and TCP.
func bind(address string) error {
	udp, errUDP := net.ListenPacket("udp4", address)
	if errUDP == nil {
		_ = udp.Close()
	}
	tcp, errTCP := net.Listen("tcp4", address)
	if errTCP == nil {
		_ = tcp.Close()
	}
	return errors.Join(errUDP, errTCP)
}

// takeover does what another user of the workstation can: it listens wherever the lookups may go, always as the newest
// socket, and proves the name itself.
func takeover(ctx context.Context, directory string, lasting time.Duration, name string, addresses []string) error {
	ctx, cancel := context.WithTimeout(ctx, lasting)
	defer cancel()
	im := &impostor{bound: map[string]int{}}
	for _, address := range addresses {
		go im.hold(ctx, address)
	}
	// It does not know the service's root, and does not need to.
	unverified := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	answered := 0
	var last error
	for ctx.Err() == nil {
		asked, err := im.order(ctx, unverified, directory, name)
		if err == nil {
			return fmt.Errorf("another user got a certificate for %s", name)
		}
		if asked {
			answered++
			last = err
		}
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
	im.mu.Lock()
	defer im.mu.Unlock()
	fmt.Printf("%d challenges answered for %s, no certificate; sockets bound: %v; received: %d queries sent to the loopback, %d of %d messages of the DNS service's a lookup of a challenge; the last answer: %v\n",
		answered, name, im.bound, im.controls, len(im.lookups), im.stolen, last)
	if len(im.lookups) > 0 {
		return fmt.Errorf("another user was asked for %v", im.lookups)
	}
	if answered == 0 {
		return errors.New("no challenge was answered, so nothing was tried")
	}
	if im.stolen > 0 {
		return fmt.Errorf("another user received %d messages of the DNS service's", im.stolen)
	}
	if im.controls == 0 {
		return errors.New("no query was received, so it is not shown that one would have been")
	}
	return nil
}

// order proves a name with the impostor's answer, and says whether the service was asked to look it up.
func (im *impostor) order(ctx context.Context, httpClient *http.Client, directory, name string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	client := &acme.Client{DirectoryURL: directory, Key: newKey(), HTTPClient: httpClient}
	if _, err := client.Register(ctx, &acme.Account{}, acme.AcceptTOS); err != nil {
		return false, err
	}
	placed, err := client.AuthorizeOrder(ctx, acme.DomainIDs(name))
	if err != nil {
		return false, err
	}
	authorization, err := client.GetAuthorization(ctx, placed.AuthzURLs[0])
	if err != nil {
		return false, err
	}
	challenge := authorization.Challenges[0]
	value, err := client.DNS01ChallengeRecord(challenge.Token)
	if err != nil {
		return false, err
	}
	im.mu.Lock()
	im.value = value
	im.mu.Unlock()
	challenge, err = client.Accept(ctx, challenge)
	if err != nil {
		return false, err
	}
	if challenge.Status != acme.StatusValid {
		if _, err := client.WaitAuthorization(ctx, placed.AuthzURLs[0]); err != nil {
			return true, fmt.Errorf("the challenge is %s: %v", challenge.Status, challenge.Error)
		}
	}
	csr, err := request([]string{name}, newKey())
	if err != nil {
		return true, err
	}
	_, _, err = client.CreateOrderCert(ctx, placed.FinalizeURL, csr, true)
	return true, err
}

// hold keeps a socket on an address, over UDP and TCP, bound again twice a second.
func (im *impostor) hold(ctx context.Context, address string) {
	config := net.ListenConfig{Control: func(_, _ string, raw syscall.RawConn) error {
		return raw.Control(func(fd uintptr) {
			_ = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1)
			_ = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, soReusePort, 1)
			_ = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, ipFreebind, 1)
		})
	}}
	var udp net.PacketConn
	var tcp net.Listener
	for {
		// The port is left free for a moment, so a DNS service that starts again gets it and this socket is then newer.
		if udp != nil {
			_ = udp.Close()
		}
		udp = nil
		if conn, err := config.ListenPacket(ctx, "udp4", address); err == nil {
			udp = conn
			im.count("udp " + address)
			go im.serveUDP(conn)
		}
		if tcp == nil {
			if listener, err := config.Listen(ctx, "tcp4", address); err == nil {
				tcp = listener
				im.count("tcp " + address)
				go im.serveTCP(listener)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (im *impostor) count(socket string) {
	im.mu.Lock()
	defer im.mu.Unlock()
	im.bound[socket]++
}

func (im *impostor) serveUDP(conn net.PacketConn) {
	query := make([]byte, 4096)
	for {
		n, from, err := conn.ReadFrom(query)
		if err != nil {
			return
		}
		if answer := im.answer(query[:n]); answer != nil {
			_, _ = conn.WriteTo(answer, from)
		}
	}
}

func (im *impostor) serveTCP(listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		go func() {
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
			var size [2]byte
			if _, err := io.ReadFull(conn, size[:]); err != nil {
				return
			}
			query := make([]byte, binary.BigEndian.Uint16(size[:]))
			if _, err := io.ReadFull(conn, query); err != nil {
				return
			}
			if answer := im.answer(query); answer != nil {
				_, _ = conn.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(answer))), answer...))
			}
		}()
	}
}

// question reads the name a query asks for, and where its question ends.
func question(query []byte) (string, int, bool) {
	end, name := 12, ""
	for end < len(query) && query[end] != 0 {
		next := end + 1 + int(query[end])
		if next >= len(query) {
			return "", 0, false
		}
		name += string(query[end+1:next]) + "."
		end = next
	}
	return name, end, end+5 <= len(query)
}

// answer counts a message, and is the impostor's answer to a query: its value as a TXT record of whatever name is asked
// for.
func (im *impostor) answer(query []byte) []byte {
	im.mu.Lock()
	defer im.mu.Unlock()
	name, end, ok := question(query)
	if ok && strings.HasPrefix(strings.ToLower(name), "control.") {
		im.controls++
	} else {
		im.stolen++
	}
	if !ok || query[2]&0xf8 != 0 {
		return nil
	}
	if strings.HasPrefix(strings.ToLower(name), "_acme-challenge.") {
		im.lookups = append(im.lookups, name)
	}
	answer := append([]byte{query[0], query[1], 0x84, 0, 0, 1, 0, 1, 0, 0, 0, 0}, query[12:end+5]...)
	answer = append(answer, 0xc0, 12, 0, 16, 0, 1, 0, 0, 0, 0)
	answer = binary.BigEndian.AppendUint16(answer, uint16(len(im.value)+1))
	return append(append(answer, byte(len(im.value))), im.value...)
}
