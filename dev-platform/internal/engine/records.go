// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/miekg/dns"

	"github.com/a-h-i/autark8s/dev-platform/internal/serve"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// recordZones finds the running DNS service and the zones it serves.
func (e *Engine) recordZones(ctx context.Context, namespace string) (dnsZone, []string, error) {
	ns, err := e.readyNamespace(ctx, namespace, "manage DNS records")
	if err != nil {
		return dnsZone{}, nil, err
	}
	rec, err := e.recordedService(ctx, namespace, protocol.ServiceDNS)
	if err != nil {
		return dnsZone{}, nil, err
	}
	state, err := e.serviceState(ctx, serviceUnit(namespace, protocol.ServiceDNS))
	if err != nil {
		return dnsZone{}, nil, err
	}
	if state != protocol.ServiceRunning {
		return dnsZone{}, nil, fail(protocol.CodeConflict, "namespace %s's DNS service does not run: start it with autark8s-dev service start dns --namespace %s", namespace, namespace)
	}
	return dnsZone{At: e.services.RecordServer(ns), KeyName: ns.Name, Secret: rec.Secret}, e.zones(rec), nil
}

// Records lists visible A records from their closest zones, excluding reserved names.
func (e *Engine) Records(ctx context.Context, namespace string) ([]protocol.Record, error) {
	z, zones, err := e.recordZones(ctx, namespace)
	if err != nil {
		return nil, err
	}
	records := []protocol.Record{}
	for _, zone := range zones {
		z.Name = zone
		owners, err := z.recordOwners(ctx)
		if err != nil {
			return nil, err
		}
		for name, owner := range owners {
			if closestZone(name, zones) != zone || reservedService(name, zones[0]) != "" || nameServerRecord(name, zones) {
				continue
			}
			for _, a := range owner.addresses {
				records = append(records, protocol.Record{Name: name, Address: a.A.String()})
			}
		}
	}
	slices.SortFunc(records, func(a, b protocol.Record) int {
		if a.Name != b.Name {
			return strings.Compare(a.Name, b.Name)
		}
		return strings.Compare(a.Address, b.Address)
	})
	return records, nil
}

// closestZone is the most specific zone serving a name under the suffix.
func closestZone(name string, zones []string) string {
	zone := zones[0]
	for _, candidate := range zones {
		if len(candidate) > len(zone) && under(name, candidate) {
			zone = candidate
		}
	}
	return zone
}

// nameServerRecord identifies the address each zone publishes for its name server.
func nameServerRecord(name string, zones []string) bool {
	zone, ok := strings.CutPrefix(name, "ns.")
	return ok && slices.Contains(zones, zone)
}

// recordTarget resolves a relative or full name and reads its current A records from the closest zone.
func (e *Engine) recordTarget(ctx context.Context, namespace, given string) (dnsZone, string, recordOwner, error) {
	z, zones, err := e.recordZones(ctx, namespace)
	if err != nil {
		return z, "", recordOwner{}, err
	}
	name, err := namespaceDNSName(zones[0], given, "record")
	if err != nil {
		return z, "", recordOwner{}, err
	}
	if nameServerRecord(name, zones) {
		return z, "", recordOwner{}, fail(protocol.CodeRefused, "%s is reserved for the name server: choose another name", name)
	}
	z.Name = closestZone(name, zones)
	owners, err := z.recordOwners(ctx)
	if err != nil {
		return z, "", recordOwner{}, err
	}
	return z, name, owners[name], nil
}

// AddRecord adds one IPv4 address unless already present and refuses to replace other addresses.
func (e *Engine) AddRecord(ctx context.Context, namespace, given, address string) (protocol.RecordChange, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var unchanged protocol.RecordChange
	ip, err := netip.ParseAddr(address)
	if err != nil || !ip.Is4() {
		return unchanged, fail(protocol.CodeInvalid, "%q is not an IPv4 address: use an address like 198.51.100.21", address)
	}
	z, name, old, err := e.recordTarget(ctx, namespace, given)
	if err != nil {
		return unchanged, err
	}
	if old.alias {
		return unchanged, fail(protocol.CodeConflict, "%s is an alias: choose another name for the address", name)
	}
	for _, rr := range old.addresses {
		if rr.A.String() == address {
			return protocol.RecordChange{Name: name}, nil
		}
	}
	if len(old.addresses) > 0 {
		return unchanged, fail(protocol.CodeConflict, "%s already points to %s: remove its addresses first to change them", name, old.addresses[0].A)
	}
	update := new(dns.Msg).SetUpdate(dns.Fqdn(z.Name))
	a := &dns.A{Hdr: dns.RR_Header{Name: dns.Fqdn(name), Rrtype: dns.TypeA, Ttl: 60}, A: ip.AsSlice()}
	update.RRsetNotUsed([]dns.RR{a, &dns.CNAME{Hdr: dns.RR_Header{Name: a.Hdr.Name, Rrtype: dns.TypeCNAME}}})
	update.Insert([]dns.RR{a})
	if err := z.applyRecords(ctx, update); err != nil {
		return unchanged, err
	}
	return protocol.RecordChange{Name: name, Changed: true}, nil
}

// RemoveRecord removes all addresses only if the set still matches the transfer.
func (e *Engine) RemoveRecord(ctx context.Context, namespace, given string) (protocol.RecordChange, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	z, name, old, err := e.recordTarget(ctx, namespace, given)
	if err != nil {
		return protocol.RecordChange{Name: name}, err
	}
	if len(old.addresses) == 0 {
		serve.NothingRemoved(ctx)
		return protocol.RecordChange{Name: name}, nil
	}
	update := new(dns.Msg).SetUpdate(dns.Fqdn(z.Name))
	var removed []string
	for _, a := range old.addresses {
		update.Used([]dns.RR{a})
		removed = append(removed, a.A.String())
	}
	update.RemoveRRset([]dns.RR{old.addresses[0]})
	if err := z.applyRecords(ctx, update); err != nil {
		return protocol.RecordChange{}, err
	}
	slices.Sort(removed)
	return protocol.RecordChange{Name: name, Changed: true, Removed: removed}, nil
}

// signRecordRequest sets the namespace key for both the request and its answers.
func (z dnsZone) signRecordRequest(request *dns.Msg) map[string]string {
	key := dns.Fqdn(z.KeyName)
	request.SetTsig(key, dns.HmacSHA256, tsigFudge, time.Now().Unix())
	return map[string]string{key: z.Secret}
}

// recordOwner holds the addresses or alias found at one DNS name.
type recordOwner struct {
	addresses []*dns.A
	alias     bool
}

// recordOwners reads addresses and aliases from a signed transfer, discarding incomplete results.
func (z dnsZone) recordOwners(ctx context.Context) (map[string]recordOwner, error) {
	ctx, cancel := context.WithTimeout(ctx, dnsUpdateLimit)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp4", z.At.String())
	if err != nil {
		return nil, fail(protocol.CodeInternal, "cannot reach DNS at %s: %v", z.At, err)
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()
	request := new(dns.Msg).SetAxfr(dns.Fqdn(z.Name))
	transfer := dns.Transfer{Conn: &dns.Conn{Conn: conn}, TsigSecret: z.signRecordRequest(request)}
	parts, err := transfer.In(request, z.At.String())
	if err != nil {
		return nil, fail(protocol.CodeInternal, "cannot request zone %s: %v", z.Name, err)
	}
	owners := make(map[string]recordOwner)
	for part := range parts {
		if part.Error != nil {
			return nil, fail(protocol.CodeInternal, "cannot verify or read zone %s: %v", z.Name, part.Error)
		}
		for _, rr := range part.RR {
			name := strings.TrimSuffix(strings.ToLower(rr.Header().Name), ".")
			owner := owners[name]
			switch r := rr.(type) {
			case *dns.A:
				owner.addresses = append(owner.addresses, r)
			case *dns.CNAME:
				owner.alias = true
			default:
				continue
			}
			owners[name] = owner
		}
	}
	return owners, nil
}

// applyRecords sends a conditional update and requires a signed answer.
func (z dnsZone) applyRecords(ctx context.Context, request *dns.Msg) error {
	client := dns.Client{Net: "tcp4", Timeout: dnsUpdateLimit, TsigSecret: z.signRecordRequest(request)}
	answer, _, err := client.ExchangeContext(ctx, request, z.At.String())
	if err != nil {
		return fail(protocol.CodeInternal, "cannot update zone %s: %v", z.Name, err)
	}
	if sig := answer.IsTsig(); sig == nil || sig.Error != 0 {
		return fail(protocol.CodeInternal, "cannot verify the DNS answer for %s", z.Name)
	}
	switch answer.Rcode {
	case dns.RcodeSuccess:
		return nil
	case dns.RcodeYXRrset, dns.RcodeNXRrset:
		return fail(protocol.CodeConflict, "%s changed during the update: try again", strings.TrimSuffix(request.Ns[0].Header().Name, "."))
	default:
		return fail(protocol.CodeInternal, "DNS refused the request for %s (code %d): run autark8s-dev namespace up %s", z.Name, answer.Rcode, z.KeyName)
	}
}
