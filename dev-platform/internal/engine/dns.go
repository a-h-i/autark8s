// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// DNSImage is BIND 9.20, pinned by digest; the digest is of an amd64 image only.
const DNSImage = "docker.io/internetsystemsconsortium/bind9@sha256:978201d91548ec63c3b1c1befd5e6a3c9fa127f79f9058fd82d8e3493fe90ce1"

// DNSPort is the port the workstation reaches the DNS service on, on its namespace's first gateway; servers use port 53.
const DNSPort = 10053

// dnsForwarder is systemd-resolved's stub: names it does not answer follow the workstation's own resolvers.
var dnsForwarder = netip.MustParseAddr("127.0.0.53")

// The DNS service's files: its configuration folder, mounted read-only, and its zones folder, which BIND writes.
const (
	dnsConfDir  = "/etc/bind"
	dnsZonesDir = "/var/lib/bind"
)

// zoneFiles are the names of a zone's files in the zones folder: its records, and BIND's journal of their updates.
func zoneFiles(zone string) (records, journal string) {
	return zone + ".db", zone + ".db.jnl"
}

// serviceLabels are the labels right under a namespace's suffix that name its services, and that no zone takes.
var serviceLabels = []string{acmeLabel, s3Label, registryLabel, oidcLabel}

// suffix is the domain every name of a namespace is under.
func (e *Engine) suffix(namespace string) string { return protocol.NamespaceSuffix(namespace, e.uid) }

// zones are a namespace's zones: its suffix, then those its DNS service's record holds.
func (e *Engine) zones(dns serviceRecord) []string {
	return append([]string{e.suffix(dns.Namespace)}, dns.Zones...)
}

// under says whether a name is a domain or under it.
func under(name, domain string) bool { return name == domain || strings.HasSuffix(name, "."+domain) }

// isName says whether a text is labels of a domain name, within a name's length.
func isName(text string) bool {
	return len(text) <= protocol.MaxZoneName && !slices.ContainsFunc(strings.Split(text, "."), func(l string) bool { return !protocol.IsLabel(l) })
}

// zoneName expands a zone relative to the suffix or accepts its full name.
func zoneName(suffix, given string) (string, error) { return namespaceDNSName(suffix, given, "zone") }

// namespaceDNSName keeps zones and records under the suffix and outside the service names.
func namespaceDNSName(suffix, given, kind string) (string, error) {
	name := given
	if !under(given, protocol.TopDomain) {
		name = given + "." + suffix
	}
	if !isName(name) {
		return "", fail(protocol.CodeInvalid, "%q is not a %s's name: labels of 1 to 63 lower-case letters, digits and hyphens, not starting or ending with a hyphen, up to %d characters with the namespace's suffix %s",
			given, kind, protocol.MaxZoneName, suffix)
	}
	if !under(name, suffix) {
		return "", fail(protocol.CodeRefused, "%s is not under %s, as every name of the namespace is: name a %s relative to it, such as lab, or in full, such as lab.%s",
			given, suffix, kind, suffix)
	}
	if label := reservedService(name, suffix); label != "" {
		if kind == "record" {
			kind = "name"
		}
		return "", fail(protocol.CodeRefused, "%s.%s names the namespace's %s service: choose another %s", label, suffix, label, kind)
	}
	return name, nil
}

// reservedService names the service that owns a name or its parent.
func reservedService(name, suffix string) string {
	for _, label := range serviceLabels {
		if under(name, label+"."+suffix) {
			return label
		}
	}
	return ""
}

// newTSIGSecret draws a TSIG key's secret: 32 random bytes, as tsig-keygen makes for hmac-sha256.
func newTSIGSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.StdEncoding.EncodeToString(b)
}

// dnsConfig is what a namespace's DNS service is configured from.
type dnsConfig struct {
	// Listen is the namespace's first gateway, where its servers and the workstation reach the service.
	Listen netip.Addr
	// Ranges are the namespace's and its vSwitches' ranges, the only sources it resolves other names for.
	Ranges []netip.Prefix
	// Suffix is the namespace's, and its first zone, which names the ACME service.
	Suffix string
	// Zones are the zones it serves beside the suffix, each updated with the key as the suffix is.
	Zones   []string
	KeyName string
	Secret  string
}

// files are the configuration folder's files, by name. A zone's own file is written once, when it is added.
func (c dnsConfig) files() map[string]string {
	return map[string]string{
		"named.conf":               c.namedConf(),
		"key.conf":                 fmt.Sprintf("key %q {\n\talgorithm %s;\n\tsecret %q;\n};\n", c.KeyName, protocol.TSIGAlgorithm, c.Secret),
		protocol.TopDomain + ".db": zoneFile(protocol.TopDomain, c.Listen),
	}
}

// namedConf answers the namespace's zones, answers that no other .internal name exists, and forwards the rest. It answers
// only the namespace's ranges and the links', which the workstation's own queries come from, and opens no control
// channel. The namespace's loopback takes its services' lookups, answered from its own zones alone.
func (c dnsConfig) namedConf() string {
	ranges := make([]string, len(c.Ranges))
	for i, r := range c.Ranges {
		ranges[i] = r.Masked().String() + ";"
	}
	recursive := strings.Join(append(ranges, protocol.LinkRange().String()+";"), " ")
	listen := fmt.Sprintf("listen-on port 53 { %[1]s; 127.0.0.1; };\n\tlisten-on port %[2]d { %[1]s; };", c.Listen, DNSPort)
	var b strings.Builder
	fmt.Fprintf(&b, "include %q;\n", dnsConfDir+"/key.conf")
	b.WriteString("controls { };\n")
	fmt.Fprintf(&b, `options {
	directory %[1]q;
	pid-file none;
	session-keyfile none;
	max-cache-size 64m;
	%[2]s
	listen-on-v6 { none; };
	allow-query { %[3]s 127.0.0.1; };
	recursion yes;
	allow-recursion { %[3]s };
	allow-query-cache { %[3]s };
	forwarders { %[4]s; };
	forward only;
	dnssec-validation no;
	allow-transfer { none; };
	notify no;
};
`, dnsZonesDir, listen, recursive, internetResolver)
	fmt.Fprintf(&b, "zone %q { type primary; file %q; };\n", protocol.TopDomain, dnsConfDir+"/"+protocol.TopDomain+".db")
	for _, zone := range append([]string{c.Suffix}, c.Zones...) {
		records, _ := zoneFiles(zone)
		fmt.Fprintf(&b, "zone %q { type primary; file %q; update-policy { grant %[3]q zonesub ANY; }; allow-transfer { key %[3]q; }; };\n",
			zone, dnsZonesDir+"/"+records, c.KeyName)
	}
	return b.String()
}

// suffixFile is the suffix's zone as it begins: it names the ACME service alone.
func suffixFile(suffix string, listen netip.Addr) string {
	return zoneFile(suffix, listen) + fmt.Sprintf("%s IN A %s\n", acmeLabel, listen)
}

// zoneFile is an empty zone whose name server is the service's address.
func zoneFile(zone string, listen netip.Addr) string {
	return fmt.Sprintf("$TTL 60\n@ IN SOA ns.%[1]s. hostmaster.%[1]s. 1 3600 600 86400 60\n@ IN NS ns.%[1]s.\nns IN A %[2]s\n", zone, listen)
}

// dnsReadyLimit bounds the wait for a started DNS service to answer.
const dnsReadyLimit = 15 * time.Second

// dnsAnswers waits until a DNS server answers a query for the SOA of internal. at an address and port.
func dnsAnswers(ctx context.Context, at netip.AddrPort) error {
	ctx, cancel := context.WithTimeout(ctx, dnsReadyLimit)
	defer cancel()
	query := []byte{0x5a, 0x38, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 8, 'i', 'n', 't', 'e', 'r', 'n', 'a', 'l', 0, 0, 6, 0, 1}
	var last error
	for {
		conn, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(at))
		if err == nil {
			_ = conn.SetDeadline(time.Now().Add(500 * time.Millisecond))
			answer := make([]byte, 512)
			var n int
			if _, err = conn.Write(query); err == nil {
				n, err = conn.Read(answer)
			}
			_ = conn.Close()
			if err == nil && n >= 12 && answer[0] == query[0] && answer[1] == query[1] && answer[2]&0x80 != 0 && answer[3]&0x0f == 0 {
				return nil
			}
		}
		last = err
		select {
		case <-ctx.Done():
			return fail(protocol.CodeInternal, "the DNS service did not answer on %s within %s: %v", at, dnsReadyLimit, last)
		case <-time.After(200 * time.Millisecond):
		}
	}
}
