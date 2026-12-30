// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/internal/iproute"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// Insides are the networks of the user's namespaces, each in a network namespace the user owns: its bridge, its vSwitches
// and its servers' taps, with no root. A unit of its own holds each, and every other unit in it ends with that one.
type Insides interface {
	// Hold makes a namespace's network namespace unless one is held, and says whether it did.
	Hold(ctx context.Context, name string) (made bool, err error)
	Held(ctx context.Context, name string) (bool, error)
	// Release ends a namespace's network namespace, with every unit in it; one not held is released.
	Release(ctx context.Context, name string) error
	// Enter reads how a process enters a held network namespace.
	Enter(ctx context.Context, name string) (Entry, error)
	Links(ctx context.Context, name string) ([]iproute.Link, error)
	// SetBridge makes the bridge with its gateways, or finishes it.
	SetBridge(ctx context.Context, name string, gateways []netip.Prefix) error
	// Connect brings up the inside end of the link to the workstation, and the way to the internet.
	Connect(ctx context.Context, name string, link protocol.Link) error
	// SetVSwitch makes a vSwitch's VLAN interface with its gateways, or finishes it.
	SetVSwitch(ctx context.Context, name string, vlan int, gateways []netip.Prefix) error
	// RemoveVSwitch removes a vSwitch's VLAN interface and takes its VLAN off every tap.
	RemoveVSwitch(ctx context.Context, name string, vlan int) error
	// SetUplink makes a host's tap on the bridge, or finishes it.
	SetUplink(ctx context.Context, name string, host int) error
	RemoveUplink(ctx context.Context, name string, host int) error
	// Attach has a host's tap carry a vSwitch's VLAN, and Detach takes it off.
	Attach(ctx context.Context, name string, vlan, host int) error
	Detach(ctx context.Context, name string, vlan, host int) error
}

// Entry is how a process enters a namespace's network namespace: the unit that holds it, which it must end with, and the
// paths of the network namespace and of the user namespace it belongs to.
type Entry struct{ Unit, User, Net string }

// command is a command run inside, as the user, with every capability there.
func (in Entry) command(command ...string) []string {
	return append([]string{"nsenter", "--preserve-credentials", "--user=" + in.User, "--net=" + in.Net, "--"}, command...)
}

// bound are the properties of a unit that runs inside: it ends when the network namespace's own unit does.
func (in Entry) bound() []string {
	return []string{"--property=BindsTo=" + in.Unit, "--property=After=" + in.Unit}
}

// The addresses of the way to the internet, which pasta makes: its own, the next hop, and the one whose port 53 is the
// workstation's resolver. They are link-local, whatever the workstation's addresses are.
const (
	internetAddress  = "169.254.2.1"
	internetGateway  = "169.254.2.2"
	internetResolver = "169.254.2.3"
)

// internetLimit bounds the wait for pasta to bring the default route.
const internetLimit = 10 * time.Second

func holderUnit(namespace string) string { return "autark8s-dev-net-" + namespace + ".service" }

func internetUnit(namespace string) string { return "autark8s-dev-internet-" + namespace + ".service" }

// HeldInsides are Insides in units of the user's systemd session, through Podman's user namespace.
type HeldInsides struct {
	// Holder is the engine's own program, which holds a network namespace when run with the argument hold.
	Holder string
}

func (h HeldInsides) Held(ctx context.Context, name string) (bool, error) {
	states, err := Systemd{}.States(ctx, []string{holderUnit(name)})
	return states[holderUnit(name)] == protocol.VMRunning, err
}

func (h HeldInsides) Hold(ctx context.Context, name string) (bool, error) {
	held, err := h.Held(ctx, name)
	if err != nil || held {
		return false, err
	}
	for _, tool := range []struct{ name, of string }{{"podman", "podman"}, {"pasta", "passt"}, {"nsenter", "util-linux"}, {"setpriv", "util-linux"}, {"nft", "nftables"}, {"ip", "iproute2"}, {"bridge", "iproute2"}} {
		if !installed(tool.name) {
			return false, fail(protocol.CodeUnsupported, "%s is not installed, and a namespace's network needs it (install the package %s)", tool.name, tool.of)
		}
	}
	if err := clearBound(ctx, holderUnit(name)); err != nil {
		return false, err
	}
	return true, transient(ctx, holderUnit(name), "The network of a namespace of the autark8s dev platform",
		[]string{"--property=Type=notify", "--property=NotifyAccess=all", "--property=TimeoutStartSec=30", "--property=TimeoutStopSec=10"},
		[]string{"podman", "unshare", h.Holder, "hold"})
}

// installed says whether a tool is on the PATH or in one of the folders of root's tools.
func installed(tool string) bool {
	if _, err := exec.LookPath(tool); err == nil {
		return true
	}
	return slices.ContainsFunc(iproute.ToolDirs, func(dir string) bool { _, err := os.Stat(dir + "/" + tool); return err == nil })
}

// clearBound stops the units bound to one that ended and forgets those that failed: systemd keeps its name taken until then.
func clearBound(ctx context.Context, unit string) error {
	out, err := exec.CommandContext(ctx, "systemctl", "--user", "show", "--property=BoundBy", "--value", "--", unit).Output()
	if err != nil {
		return fail(protocol.CodeInternal, "systemctl --user show %s: %v", unit, err)
	}
	for _, bound := range strings.Fields(string(out)) {
		if err := (Systemd{}).Kill(ctx, bound); err != nil {
			return err
		}
	}
	return nil
}

// journalCommand is the command that shows a unit of transient's in the journal, also a line whose unit the journal lost.
func journalCommand(unit string) string {
	return fmt.Sprintf("journalctl --user _SYSTEMD_USER_UNIT=%[1]s + USER_UNIT=%[1]s + SYSLOG_IDENTIFIER=%[1]s", unit)
}

// transient runs a command as a transient unit of the user's session, forgetting a failed unit of that name first. Its
// name is also its lines' identifier: the journal can lack the unit of a line whose process has ended.
func transient(ctx context.Context, unit, description string, properties, command []string) error {
	_ = systemctl(ctx, "reset-failed", unit)
	args := append([]string{"--user", "--quiet", "--unit=" + unit, "--description=" + description, "--property=SyslogIdentifier=" + unit}, properties...)
	if out, err := exec.CommandContext(ctx, "systemd-run", append(append(args, "--"), command...)...).CombinedOutput(); err != nil {
		return fail(protocol.CodeInternal, "systemd-run could not start %s: %v: %s (%s says more)",
			unit, err, strings.TrimSpace(string(out)), journalCommand(unit))
	}
	return nil
}

func (h HeldInsides) Release(ctx context.Context, name string) error {
	return Systemd{}.Kill(ctx, holderUnit(name))
}

func (h HeldInsides) Enter(ctx context.Context, name string) (Entry, error) {
	unit := holderUnit(name)
	out, err := exec.CommandContext(ctx, "systemctl", "--user", "show", "--property=MainPID", "--value", "--", unit).Output()
	if err != nil {
		return Entry{}, fail(protocol.CodeInternal, "systemctl --user show %s: %v", unit, err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || pid == 0 {
		return Entry{}, fail(protocol.CodeConflict, "namespace %s's network is down: run autark8s-dev namespace up %s", name, name)
	}
	return Entry{Unit: unit, User: fmt.Sprintf("/proc/%d/ns/user", pid), Net: fmt.Sprintf("/proc/%d/ns/net", pid)}, nil
}

// tools are ip and bridge run inside a namespace's network.
func (h HeldInsides) tools(ctx context.Context, name string) (iproute.Tools, error) {
	in, err := h.Enter(ctx, name)
	return iproute.Tools{Exec: func(ctx context.Context, stdin, tool string, args ...string) (string, error) {
		line := in.command(append([]string{tool}, args...)...)
		return iproute.RunTool(ctx, stdin, line[0], line[1:]...)
	}}, err
}

// view is the tools of a namespace's network and its links now.
func (h HeldInsides) view(ctx context.Context, name string) (iproute.Tools, []iproute.Link, error) {
	t, err := h.tools(ctx, name)
	if err != nil {
		return t, nil, err
	}
	links, err := t.Links(ctx)
	return t, links, err
}

func (h HeldInsides) Links(ctx context.Context, name string) ([]iproute.Link, error) {
	_, links, err := h.view(ctx, name)
	return links, err
}

func (h HeldInsides) SetBridge(ctx context.Context, name string, gateways []netip.Prefix) error {
	t, links, err := h.view(ctx, name)
	if err != nil {
		return err
	}
	bridge, exists := iproute.LinkNamed(links, protocol.InsideBridge)
	if !exists {
		if err := t.AddBridge(ctx, protocol.InsideBridge); err != nil {
			return err
		}
	}
	return setAddresses(ctx, t, protocol.InsideBridge, bridge.Addresses, gateways)
}

// setAddresses gives a link the addresses it lacks, and takes those not wanted off it first: one added in the subnet of
// another would go with it.
func setAddresses(ctx context.Context, t iproute.Tools, link string, held, wanted []netip.Prefix) error {
	for _, address := range held {
		if !slices.Contains(wanted, address) {
			if err := t.DeleteAddress(ctx, link, address); err != nil {
				return err
			}
		}
	}
	for _, address := range wanted {
		if !slices.Contains(held, address) {
			if err := t.AddAddress(ctx, link, address); err != nil {
				return err
			}
		}
	}
	return nil
}

func (h HeldInsides) Connect(ctx context.Context, name string, link protocol.Link) error {
	t, links, err := h.view(ctx, name)
	if err != nil {
		return err
	}
	end, _ := iproute.LinkNamed(links, protocol.InsideLink)
	if err := setAddresses(ctx, t, protocol.InsideLink, end.Addresses, []netip.Prefix{link.Inside}); err != nil {
		return err
	}
	if err := t.BringUp(ctx, protocol.InsideLink, ""); err != nil {
		return err
	}
	return h.connectInternet(ctx, name, t)
}

// connectInternet starts pasta inside unless it runs, and waits for the default route it brings. pasta opens each
// connection as the user, and forwards nothing to or from the workstation's loopback but the resolver's queries.
func (h HeldInsides) connectInternet(ctx context.Context, name string, t iproute.Tools) error {
	unit := internetUnit(name)
	states, err := Systemd{}.States(ctx, []string{unit})
	if err != nil {
		return err
	}
	if state := states[unit]; state != protocol.VMRunning && state != protocol.VMStarting {
		in, err := h.Enter(ctx, name)
		if err != nil {
			return err
		}
		command := []string{"pasta", "--foreground", "--quiet", "--userns", in.User, "--netns", in.Net, "--config-net", "--ns-ifname", protocol.InsideInternet,
			"--ipv4-only", "--address", internetAddress, "--netmask", "16", "--gateway", internetGateway,
			"--dns-forward", internetResolver, "--dns-host", dnsForwarder.String(), "--map-host-loopback", "none", "--map-guest-addr", "none",
			"--tcp-ports", "none", "--udp-ports", "none", "--tcp-ns", "none", "--udp-ns", "none"}
		properties := append([]string{"--property=Type=exec", "--property=Restart=always", "--property=RestartSec=1"}, in.bound()...)
		if err := transient(ctx, unit, "The way to the internet of a namespace of the autark8s dev platform", properties, command); err != nil {
			return err
		}
	}
	deadline := time.Now().Add(internetLimit)
	for {
		routes, err := t.Routes(ctx)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(routes, func(r iproute.Route) bool { return r.Dev == protocol.InsideInternet && r.Dst.Bits() == 0 }) {
			return nil
		}
		if time.Now().After(deadline) {
			return fail(protocol.CodeInternal, "pasta brought namespace %s no way to the internet within %s: journalctl --user -u %s says why", name, internetLimit, unit)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (h HeldInsides) SetVSwitch(ctx context.Context, name string, vlan int, gateways []netip.Prefix) error {
	t, links, err := h.view(ctx, name)
	if err != nil {
		return err
	}
	if err := t.AddBridgeVLAN(ctx, protocol.InsideBridge, vlan); err != nil {
		return err
	}
	link, exists := iproute.LinkNamed(links, protocol.VLANName(vlan))
	if !exists {
		if err := t.AddVLAN(ctx, protocol.VLANName(vlan), protocol.InsideBridge, vlan); err != nil {
			return err
		}
	}
	return setAddresses(ctx, t, protocol.VLANName(vlan), link.Addresses, gateways)
}

func (h HeldInsides) RemoveVSwitch(ctx context.Context, name string, vlan int) error {
	t, links, err := h.view(ctx, name)
	if err != nil {
		return err
	}
	for _, link := range links {
		if link.Kind == "tun" && link.Master == protocol.InsideBridge {
			if err := t.DeletePortVLAN(ctx, link.Name, vlan); err != nil {
				return err
			}
		}
	}
	if _, exists := iproute.LinkNamed(links, protocol.VLANName(vlan)); exists {
		if err := t.DeleteLink(ctx, protocol.VLANName(vlan)); err != nil {
			return err
		}
	}
	return t.DeleteBridgeVLAN(ctx, protocol.InsideBridge, vlan)
}

func (h HeldInsides) SetUplink(ctx context.Context, name string, host int) error {
	t, links, err := h.view(ctx, name)
	if err != nil {
		return err
	}
	if _, exists := iproute.LinkNamed(links, protocol.TapName(host)); !exists {
		// The user namespace's root is the user, who runs the VM that opens the tap.
		if err := t.AddTap(ctx, protocol.TapName(host), 0); err != nil {
			return err
		}
	}
	return t.BringUp(ctx, protocol.TapName(host), protocol.InsideBridge)
}

func (h HeldInsides) RemoveUplink(ctx context.Context, name string, host int) error {
	t, links, err := h.view(ctx, name)
	if err != nil {
		return err
	}
	if _, exists := iproute.LinkNamed(links, protocol.TapName(host)); !exists {
		return nil
	}
	return t.DeleteLink(ctx, protocol.TapName(host))
}

func (h HeldInsides) Attach(ctx context.Context, name string, vlan, host int) error {
	t, err := h.tools(ctx, name)
	if err != nil {
		return err
	}
	return t.AddPortVLAN(ctx, protocol.TapName(host), vlan)
}

func (h HeldInsides) Detach(ctx context.Context, name string, vlan, host int) error {
	t, err := h.tools(ctx, name)
	if err != nil {
		return err
	}
	return t.DeletePortVLAN(ctx, protocol.TapName(host), vlan)
}

// insideFailed is a failure of a step inside a namespace's network as the protocol's error.
func insideFailed(name string, err error) error {
	var failure *protocol.Error
	if err == nil || errors.As(err, &failure) {
		return err
	}
	return fail(protocol.CodeInternal, "namespace %s's network: %v", name, err)
}
