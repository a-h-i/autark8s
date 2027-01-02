// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package netd

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"github.com/a-h-i/autark8s/dev-platform/internal/iproute"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// Linux is the System of a Linux workstation, through its own tools.
type Linux struct {
	iproute.Tools
	// Sysctl is the folder of the kernel's network settings.
	Sysctl string
	// Root is the folder the system trust store's files are under.
	Root string
}

// NewLinux returns the System of this workstation.
func NewLinux() *Linux {
	return &Linux{Tools: iproute.Tools{Exec: iproute.RunTool}, Sysctl: "/proc/sys/net", Root: "/"}
}

func (l *Linux) TrustStore(context.Context) (TrustStore, error) {
	return findTrustStore(l.Root, l.Exec)
}

// AddRoute refuses a range that got a route since the daemon read them.
func (l *Linux) AddRoute(ctx context.Context, link string, to netip.Prefix, via netip.Addr) error {
	err := l.Tools.AddRoute(ctx, link, to, via)
	var failed *ToolError
	if errors.As(err, &failed) && strings.Contains(failed.Stderr, "File exists") {
		return fail(protocol.CodeConflict, "the workstation has a route for %s already", to)
	}
	return err
}

// AddLink names the network namespace to ip by the daemon's own descriptor of it.
func (l *Linux) AddLink(ctx context.Context, name, alias string, netns *os.File) error {
	path := fmt.Sprintf("/proc/%d/fd/%d", os.Getpid(), netns.Fd())
	if err := l.Run(ctx, "ip", "link", "add", "name", name, "type", "veth", "peer", "name", protocol.InsideLink, "netns", path); err != nil {
		return err
	}
	if err := l.Run(ctx, "ip", "link", "set", "dev", name, "alias", alias); err != nil {
		return errors.Join(err, l.DeleteLink(context.WithoutCancel(ctx), name))
	}
	return nil
}

// linkSettings are the kernel's settings of a link, under its family's conf folder.
var linkSettings = []struct{ family, name, value string }{
	{"ipv6", "disable_ipv6", "1"},
	{"ipv4", "rp_filter", "1"},
	{"ipv4", "accept_redirects", "0"},
}

// SecureLink writes each of linkSettings for the link after udev's rule for it has run, and reads each back.
func (l *Linux) SecureLink(ctx context.Context, name string) error {
	if err := l.Run(ctx, "udevadm", "settle", "--timeout=10"); err != nil {
		return err
	}
	for _, s := range linkSettings {
		path := filepath.Join(l.Sysctl, s.family, "conf", name, s.name)
		err := os.WriteFile(path, []byte(s.value), 0)
		if s.family == "ipv6" && errors.Is(err, os.ErrNotExist) {
			continue // the kernel has no IPv6
		}
		if err != nil {
			return err
		}
		if held, err := readSetting(path); err != nil || held != s.value {
			return errors.Join(err, fmt.Errorf("%s is %q, not %q", path, held, s.value))
		}
	}
	return nil
}

func readSetting(path string) (string, error) {
	raw, err := os.ReadFile(path)
	return strings.TrimSpace(string(raw)), err
}

// SetDomainRouting turns off LLMNR, multicast DNS, DNS over TLS and DNSSEC on the link: the resolver speaks plain DNS.
func (l *Linux) SetDomainRouting(ctx context.Context, link string, resolver netip.AddrPort, domain string) error {
	settings := [][]string{{"llmnr", link, "no"}, {"mdns", link, "no"}}
	settings = append(settings, plainDNS(link)...)
	settings = append(settings, []string{"default-route", link, "no"}, []string{"dns", link, resolver.String()}, []string{"domain", link, "~" + domain})
	if err := l.setEach(ctx, settings); err != nil {
		return fail(protocol.CodeUnsupported, "systemd-resolved does not take the names of %s: %v", link, err)
	}
	return nil
}

// plainDNS are the settings of resolvectl that have a link ask its resolver with no TLS and no DNSSEC.
func plainDNS(link string) [][]string {
	return [][]string{{"dnsovertls", link, "no"}, {"dnssec", link, "no"}}
}

// setEach runs resolvectl with each setting, up to the first that fails.
func (l *Linux) setEach(ctx context.Context, settings [][]string) error {
	for _, setting := range settings {
		if err := l.Run(ctx, "resolvectl", setting...); err != nil {
			return err
		}
	}
	return nil
}
