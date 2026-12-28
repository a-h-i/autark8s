// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package iproute reads and changes interfaces and routes with the tools ip and bridge.
package iproute

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Exec runs one of the workstation's tools with a fixed argument list and returns what it printed.
type Exec func(ctx context.Context, stdin, tool string, args ...string) (string, error)

// ToolError is a tool that is not installed, or that failed.
type ToolError struct {
	Tool    string
	Args    []string
	Missing bool
	Stderr  string
	// ExitCode is the tool's exit status, or -1 when it did not exit.
	ExitCode int
}

func (e *ToolError) Error() string {
	if e.Missing {
		return e.Tool + " is not installed"
	}
	return fmt.Sprintf("%s %s: %s", e.Tool, strings.Join(e.Args, " "), strings.TrimSpace(e.Stderr))
}

// ToolDirs are the only folders a tool is run from.
var ToolDirs = []string{"/usr/sbin", "/usr/bin", "/sbin", "/bin"}

// RunTool is the Exec of a real workstation: no shell, a fixed search path and an empty environment.
func RunTool(ctx context.Context, stdin, tool string, args ...string) (string, error) {
	var path string
	for _, dir := range ToolDirs {
		candidate := filepath.Join(dir, tool)
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			path = candidate
			break
		}
	}
	if path == "" {
		return "", &ToolError{Tool: tool, Args: args, Missing: true}
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = []string{"PATH=" + strings.Join(ToolDirs, ":"), "LC_ALL=C"}
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		exitCode := -1
		var exited *exec.ExitError
		if errors.As(err, &exited) {
			exitCode = exited.ExitCode()
		}
		return stdout.String(), &ToolError{Tool: tool, Args: args, Stderr: stderr.String() + " (" + err.Error() + ")", ExitCode: exitCode}
	}
	return stdout.String(), nil
}

// Link is a network interface.
type Link struct {
	Name string
	// Kind is the interface's type as the kernel names it: bridge, tun, vlan, veth.
	Kind string
	// Master is the bridge the interface is a port of.
	Master string
	// Parent is the interface a VLAN interface sits on.
	Parent string
	Alias  string
	VLAN   int
	// Addresses are the interface's IPv4 addresses with their prefix lengths.
	Addresses []netip.Prefix
}

// Route is an IPv4 route, from any routing table.
type Route struct {
	Dst netip.Prefix
	// Via is the next hop, or the zero Addr for a route without one.
	Via netip.Addr
	Dev string
	// Type is empty for a unicast route.
	Type string
}

// LinkNamed finds a link by name.
func LinkNamed(links []Link, name string) (Link, bool) {
	for _, link := range links {
		if link.Name == name {
			return link, true
		}
	}
	return Link{}, false
}

// Tools reads and changes the interfaces and routes of the network namespace its Exec runs ip and bridge in.
type Tools struct{ Exec Exec }

type ipLink struct {
	Name     string `json:"ifname"`
	Master   string `json:"master"`
	Parent   string `json:"link"`
	Alias    string `json:"ifalias"`
	LinkInfo struct {
		Kind string `json:"info_kind"`
		Data struct {
			ID int `json:"id"`
		} `json:"info_data"`
	} `json:"linkinfo"`
}

type ipAddresses struct {
	Name      string `json:"ifname"`
	Addresses []struct {
		Local  string `json:"local"`
		Prefix int    `json:"prefixlen"`
	} `json:"addr_info"`
}

type ipRoute struct {
	Dst     string `json:"dst"`
	Gateway string `json:"gateway"`
	Dev     string `json:"dev"`
	Type    string `json:"type"`
}

// Links reads every interface with its IPv4 addresses.
func (t Tools) Links(ctx context.Context) ([]Link, error) {
	var rawLinks []ipLink
	if err := t.readJSON(ctx, &rawLinks, "ip", "-details", "-json", "link", "show"); err != nil {
		return nil, err
	}
	var rawAddresses []ipAddresses
	if err := t.readJSON(ctx, &rawAddresses, "ip", "-json", "-4", "address", "show"); err != nil {
		return nil, err
	}
	addresses := map[string][]netip.Prefix{}
	for _, entry := range rawAddresses {
		for _, a := range entry.Addresses {
			addr, err := netip.ParseAddr(a.Local)
			if err != nil {
				return nil, fmt.Errorf("ip address show: %s: %w", entry.Name, err)
			}
			addresses[entry.Name] = append(addresses[entry.Name], netip.PrefixFrom(addr, a.Prefix))
		}
	}
	links := make([]Link, 0, len(rawLinks))
	for _, raw := range rawLinks {
		link := Link{
			Name: raw.Name, Kind: raw.LinkInfo.Kind, Master: raw.Master, Alias: raw.Alias,
			Addresses: addresses[raw.Name],
		}
		if link.Kind == "vlan" {
			link.Parent, link.VLAN = raw.Parent, raw.LinkInfo.Data.ID
		}
		links = append(links, link)
	}
	return links, nil
}

// OverlappingRoute finds a route of the workstation that a subnet would overlap. A route that covers everything
// does not count: a default route, or one of the two halves a VPN replaces it with.
func OverlappingRoute(subnet netip.Prefix, routes []Route) (Route, bool) {
	for _, route := range routes {
		if route.Type == "broadcast" || route.Dst.Bits() <= 1 {
			continue
		}
		if route.Dst.Overlaps(subnet.Masked()) {
			return route, true
		}
	}
	return Route{}, false
}

// Routes reads the IPv4 routes of every table.
func (t Tools) Routes(ctx context.Context) ([]Route, error) {
	var raw []ipRoute
	if err := t.readJSON(ctx, &raw, "ip", "-json", "-4", "route", "show", "table", "all"); err != nil {
		return nil, err
	}
	routes := make([]Route, 0, len(raw))
	for _, r := range raw {
		route := Route{Dev: r.Dev, Type: r.Type}
		if r.Gateway != "" {
			via, err := netip.ParseAddr(r.Gateway)
			if err != nil {
				return nil, fmt.Errorf("ip route show: %w", err)
			}
			route.Via = via
		}
		switch {
		case r.Dst == "default":
			route.Dst = netip.PrefixFrom(netip.IPv4Unspecified(), 0)
		case strings.Contains(r.Dst, "/"):
			dst, err := netip.ParsePrefix(r.Dst)
			if err != nil {
				return nil, fmt.Errorf("ip route show: %w", err)
			}
			route.Dst = dst
		default:
			dst, err := netip.ParseAddr(r.Dst)
			if err != nil {
				return nil, fmt.Errorf("ip route show: %w", err)
			}
			route.Dst = netip.PrefixFrom(dst, 32)
		}
		routes = append(routes, route)
	}
	return routes, nil
}

// AddBridge makes a VLAN-aware bridge, up.
func (t Tools) AddBridge(ctx context.Context, name string) error {
	return t.Run(ctx, "ip", "link", "add", "name", name, "up", "type", "bridge", "vlan_filtering", "1", "stp_state", "0")
}

// AddTap makes a tap owned by a user of the network namespace's user namespace.
func (t Tools) AddTap(ctx context.Context, name string, uid uint32) error {
	return t.Run(ctx, "ip", "tuntap", "add", "dev", name, "mode", "tap", "user", strconv.FormatUint(uint64(uid), 10), "vnet_hdr")
}

// AddVLAN makes a VLAN interface of a bridge, up.
func (t Tools) AddVLAN(ctx context.Context, name, bridge string, vlan int) error {
	return t.Run(ctx, "ip", "link", "add", "link", bridge, "name", name, "up", "type", "vlan", "id", strconv.Itoa(vlan))
}

// AddBridgeVLAN lets a bridge itself carry a VLAN.
func (t Tools) AddBridgeVLAN(ctx context.Context, bridge string, vlan int) error {
	return t.Run(ctx, "bridge", "vlan", "add", "vid", strconv.Itoa(vlan), "dev", bridge, "self")
}

// BringUp sets a link up, as a port of master when one is named.
func (t Tools) BringUp(ctx context.Context, name, master string) error {
	if master == "" {
		return t.Run(ctx, "ip", "link", "set", "dev", name, "up")
	}
	return t.Run(ctx, "ip", "link", "set", "dev", name, "master", master, "up")
}

func (t Tools) AddAddress(ctx context.Context, link string, address netip.Prefix) error {
	return t.Run(ctx, "ip", "address", "add", address.String(), "dev", link)
}

func (t Tools) DeleteAddress(ctx context.Context, link string, address netip.Prefix) error {
	return t.Run(ctx, "ip", "address", "del", address.String(), "dev", link)
}

func (t Tools) DeleteLink(ctx context.Context, name string) error {
	return t.Run(ctx, "ip", "link", "delete", "dev", name)
}

// AddPortVLAN lets a bridge port carry a VLAN, tagged.
func (t Tools) AddPortVLAN(ctx context.Context, port string, vlan int) error {
	return t.Run(ctx, "bridge", "vlan", "add", "vid", strconv.Itoa(vlan), "dev", port)
}

func (t Tools) DeletePortVLAN(ctx context.Context, port string, vlan int) error {
	return t.Run(ctx, "bridge", "vlan", "del", "vid", strconv.Itoa(vlan), "dev", port)
}

// DeleteBridgeVLAN stops a bridge itself carrying a VLAN.
func (t Tools) DeleteBridgeVLAN(ctx context.Context, bridge string, vlan int) error {
	return t.Run(ctx, "bridge", "vlan", "del", "vid", strconv.Itoa(vlan), "dev", bridge, "self")
}

// AddRoute sends a range through a next hop on a link; it fails when the range has a route.
func (t Tools) AddRoute(ctx context.Context, link string, to netip.Prefix, via netip.Addr) error {
	return t.Run(ctx, "ip", "route", "add", to.String(), "via", via.String(), "dev", link)
}

func (t Tools) DeleteRoute(ctx context.Context, link string, to netip.Prefix) error {
	return t.Run(ctx, "ip", "route", "del", to.String(), "dev", link)
}

// Run runs one tool for its effect.
func (t Tools) Run(ctx context.Context, tool string, args ...string) error {
	_, err := t.Exec(ctx, "", tool, args...)
	return err
}

func (t Tools) readJSON(ctx context.Context, into any, tool string, args ...string) error {
	out, err := t.Exec(ctx, "", tool, args...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(out), into); err != nil {
		return fmt.Errorf("%s %s: %w", tool, strings.Join(args, " "), err)
	}
	return nil
}
