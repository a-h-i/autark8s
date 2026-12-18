// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package hold keeps a namespace's network namespace: a process that makes one and stays in it.
package hold

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/a-h-i/autark8s/dev-platform/internal/iproute"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// Run makes a network namespace on the calling thread, which the caller has locked as the process's main thread, and
// stays in it until ctx ends. It tells systemd once the namespace is ready, and which process holds it. The rest of the
// process stays on the workstation's network, to see its addresses change.
func Run(ctx context.Context) error {
	changes, err := addressChanges()
	if err != nil {
		return err
	}
	notify, err := notifier()
	if err != nil {
		return err
	}
	addresses, err := workstationAddresses()
	if err != nil {
		return err
	}
	if err := unix.Unshare(unix.CLONE_NEWNET); err != nil {
		return fmt.Errorf("making a network namespace: %w", err)
	}
	if err := setUp(); err != nil {
		return err
	}
	if err := (iproute.Tools{Exec: iproute.RunTool}).BringUp(ctx, "lo", ""); err != nil {
		return err
	}
	if _, err := iproute.RunTool(ctx, rules(addresses), "nft", "-f", "-"); err != nil {
		return err
	}
	if err := notify(fmt.Sprintf("MAINPID=%d\nREADY=1", os.Getpid())); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case change := <-changes:
			if change.err != nil {
				return change.err
			}
			if slices.Equal(change.addresses, addresses) {
				continue
			}
			addresses = change.addresses
			if _, err := iproute.RunTool(ctx, rules(addresses), "nft", "-f", "-"); err != nil {
				return err
			}
		}
	}
}

// setUp has the namespace route, and filter by reverse path loosely whatever the workstation's defaults it took: a
// reply may come from a server's vSwitch address through its uplink, and the rules hold what a server may send.
func setUp() error {
	return errors.Join(
		os.WriteFile("/proc/sys/net/ipv4/ip_forward", []byte("1"), 0),
		os.WriteFile("/proc/sys/net/ipv4/conf/all/rp_filter", []byte("2"), 0),
		os.WriteFile("/proc/sys/net/ipv4/conf/default/rp_filter", []byte("2"), 0))
}

// rules are the namespace's nftables rules, replaced whole: a server opens no connection to the workstation, neither
// through the link nor, as pasta would carry it, at an address the workstation holds. An interface with no rule of its own is held
// to the same. What it sends with a source address
// outside the namespace's subnets goes to other servers of its bridge alone, which br_netfilter hands to these rules too.
func rules(workstation []netip.Addr) string {
	elements := ""
	if len(workstation) > 0 {
		listed := make([]string, len(workstation))
		for i, address := range workstation {
			listed[i] = address.String()
		}
		elements = "elements = { " + strings.Join(listed, ", ") + " }"
	}
	return fmt.Sprintf(`table ip autark8s_dev
delete table ip autark8s_dev
table ip autark8s_dev {
	set workstation {
		type ipv4_addr
		%[1]s
	}
	chain forward {
		type filter hook forward priority filter; policy accept;
		iifname { "%[3]s", "%[4]s" } accept
		iifname "%[2]s" oifname "%[2]s" accept
		fib saddr oifname != "%[2]s*" counter drop
		ct state established,related accept
		oifname "%[3]s" counter reject with icmp admin-prohibited
		ip daddr 169.254.0.0/16 counter reject with icmp admin-prohibited
		ip daddr @workstation counter reject with icmp admin-prohibited
	}
}
`, elements, protocol.InsideBridge, protocol.InsideLink, protocol.InsideInternet)
}

// workstationAddresses are the IPv4 addresses of the calling thread's network but its loopback's, in order.
func workstationAddresses() ([]netip.Addr, error) {
	held, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	var addresses []netip.Addr
	for _, address := range held {
		if prefix, err := netip.ParsePrefix(address.String()); err == nil && prefix.Addr().Is4() && !prefix.Addr().IsLoopback() {
			addresses = append(addresses, prefix.Addr())
		}
	}
	slices.SortFunc(addresses, netip.Addr.Compare)
	return slices.Compact(addresses), nil
}

type addressChange struct {
	addresses []netip.Addr
	err       error
}

// addressChanges sends the workstation's addresses after each change of them, until a failure.
func addressChanges() (<-chan addressChange, error) {
	socket, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.NETLINK_ROUTE)
	if err != nil {
		return nil, err
	}
	if err := unix.Bind(socket, &unix.SockaddrNetlink{Family: unix.AF_NETLINK, Groups: unix.RTMGRP_IPV4_IFADDR}); err != nil {
		return nil, errors.Join(err, unix.Close(socket))
	}
	changes := make(chan addressChange)
	go func() {
		buffer := make([]byte, 64<<10)
		for {
			// ENOBUFS is changes lost, which reading the addresses makes good.
			if _, _, err := unix.Recvfrom(socket, buffer, 0); err != nil && err != unix.EINTR && err != unix.ENOBUFS {
				changes <- addressChange{err: fmt.Errorf("waiting for the workstation's addresses to change: %w", err)}
				return
			}
			addresses, err := workstationAddresses()
			changes <- addressChange{addresses, err}
		}
	}()
	return changes, nil
}

// notifier connects to the socket systemd gave the unit, and returns what sends on it; without one it sends nothing.
func notifier() (func(state string) error, error) {
	path := os.Getenv("NOTIFY_SOCKET")
	if path == "" {
		return func(string) error { return nil }, nil
	}
	conn, err := net.DialTimeout("unixgram", path, 5*time.Second)
	if err != nil {
		return nil, err
	}
	return func(state string) error {
		_, err := conn.Write([]byte(state))
		return err
	}, nil
}
