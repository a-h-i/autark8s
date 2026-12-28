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

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

var recordServer = dnsAddress

func (e *Engine) recordZones(ctx context.Context, namespace string) (dnsZone, []string, error) {
	ns, err := e.readyNamespace(ctx, namespace, "manage DNS records")
	if err != nil {
		return dnsZone{}, nil, err
	}
	rec, err := e.recordedService(ctx, namespace, protocol.ServiceDNS)
	if err != nil {
		return dnsZone{}, nil, err
	}
	return dnsZone{At: recordServer(ns), KeyName: ns.Name, Secret: rec.Secret}, e.zones(rec), nil
}

func (e *Engine) Records(ctx context.Context, namespace string) ([]protocol.Record, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	z, zones, err := e.recordZones(ctx, namespace)
	if err != nil {
		return nil, err
	}
	records := []protocol.Record{}
	for _, zone := range zones {
		z.Name = zone
		addresses, err := z.addresses(ctx)
		if err != nil {
			return nil, err
		}
		for _, a := range addresses {
			name := strings.TrimSuffix(strings.ToLower(a.Hdr.Name), ".")
			records = append(records, protocol.Record{Name: name, Address: a.A.String()})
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

func recordTarget(given string, zones []string) (string, string, error) {
	suffix := zones[0]
	name := given
	if !under(name, protocol.TopDomain) {
		name += "." + suffix
	}
	if !isName(name) {
		return "", "", fail(protocol.CodeInvalid, "%q is not a DNS record name: use lower-case labels like k8s.demo", given)
	}
	if !under(name, suffix) {
		return "", "", fail(protocol.CodeRefused, "%s is not under %s: use a name like k8s.demo", name, suffix)
	}
	for _, label := range serviceLabels {
		if under(name, label+"."+suffix) {
			return "", "", fail(protocol.CodeRefused, "%s is reserved for the %s service: choose another name", name, label)
		}
	}
	zone := suffix
	for _, candidate := range zones {
		if name == "ns."+candidate {
			return "", "", fail(protocol.CodeRefused, "%s is reserved for the name server: choose another name", name)
		}
		if len(candidate) > len(zone) && under(name, candidate) {
			zone = candidate
		}
	}
	return name + ".", zone, nil
}

func (e *Engine) changeRecord(ctx context.Context, namespace, given string, spec *protocol.RecordSpec) (protocol.RecordChange, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var unchanged protocol.RecordChange
	z, zones, err := e.recordZones(ctx, namespace)
	if err != nil {
		return unchanged, err
	}
	name, zone, err := recordTarget(given, zones)
	if err != nil {
		return unchanged, err
	}
	z.Name = zone
	var address netip.Addr
	if spec != nil {
		address, err = netip.ParseAddr(spec.Address)
		if err != nil || !address.Is4() {
			return unchanged, fail(protocol.CodeInvalid, "%q is not an IPv4 address: use an address like 198.51.100.21", spec.Address)
		}
	}
	addresses, err := z.addresses(ctx)
	if err != nil {
		return unchanged, err
	}
	var old *dns.A
	for _, a := range addresses {
		if !strings.EqualFold(a.Hdr.Name, name) {
			continue
		}
		if old != nil {
			return unchanged, fail(protocol.CodeConflict, "%s has several addresses: use nsupdate to change a specific one", name)
		}
		old = a
	}
	update := new(dns.Msg).SetUpdate(dns.Fqdn(zone))
	if spec == nil {
		if old == nil {
			return unchanged, nil
		}
		update.Used([]dns.RR{old})
		update.RemoveRRset([]dns.RR{old})
	} else {
		if old != nil {
			if old.A.String() == address.String() {
				return unchanged, nil
			}
			return unchanged, fail(protocol.CodeConflict, "%s already points to %s: remove that record first to change the address", name, old.A)
		}
		a := &dns.A{Hdr: dns.RR_Header{Name: name, Rrtype: dns.TypeA, Ttl: 60}, A: address.AsSlice()}
		update.RRsetNotUsed([]dns.RR{a, &dns.CNAME{Hdr: dns.RR_Header{Name: name, Rrtype: dns.TypeCNAME}}})
		update.Insert([]dns.RR{a})
	}
	if _, err := z.signedExchange(ctx, update); err != nil {
		return unchanged, err
	}
	return protocol.RecordChange{Changed: true}, nil
}

func (z dnsZone) addresses(ctx context.Context) ([]*dns.A, error) {
	return z.signedExchange(ctx, new(dns.Msg).SetAxfr(dns.Fqdn(z.Name)))
}

func (z dnsZone) signedExchange(ctx context.Context, request *dns.Msg) ([]*dns.A, error) {
	ctx, cancel := context.WithTimeout(ctx, dnsUpdateLimit)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp4", z.At.String())
	if err != nil {
		return nil, fail(protocol.CodeInternal, "cannot reach DNS at %s: check service show dns --namespace %s: %v", z.At, z.KeyName, err)
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()
	key := dns.Fqdn(z.KeyName)
	request.SetTsig(key, dns.HmacSHA256, tsigFudge, time.Now().Unix())
	message, mac, err := dns.TsigGenerate(request, z.Secret, "", false)
	if err != nil {
		return nil, fail(protocol.CodeInternal, "cannot sign the DNS request for %s", z.Name)
	}
	wire := &dns.Conn{Conn: conn}
	if _, err := wire.Write(message); err != nil {
		return nil, fail(protocol.CodeInternal, "sending the DNS request for %s: %v", z.Name, err)
	}
	var transfer addressTransfer
	for {
		raw, err := wire.ReadMsgHeader(nil)
		if err != nil {
			return nil, fail(protocol.CodeInternal, "reading the DNS answer for %s: %v", z.Name, err)
		}
		answer := new(dns.Msg)
		if answer.Unpack(raw) != nil || answer.Id != request.Id || !answer.Response || answer.Opcode != request.Opcode || answer.Truncated {
			return nil, fail(protocol.CodeInternal, "invalid DNS answer for %s", z.Name)
		}
		sig := answer.IsTsig()
		if sig == nil || sig.Hdr.Name != key || sig.Algorithm != dns.HmacSHA256 || sig.Error != 0 || dns.TsigVerify(raw, z.Secret, mac, transfer.opened) != nil {
			return nil, fail(protocol.CodeInternal, "cannot verify the DNS answer for %s", z.Name)
		}
		mac = sig.MAC
		if answer.Rcode == dns.RcodeYXRrset || answer.Rcode == dns.RcodeNXRrset {
			return nil, fail(protocol.CodeConflict, "the address changed or an alias exists: check record ls --namespace %s", z.KeyName)
		}
		if answer.Rcode != dns.RcodeSuccess {
			return nil, fail(protocol.CodeInternal, "DNS refused the request for %s (code %d): run autark8s-dev namespace up %s", z.Name, answer.Rcode, z.KeyName)
		}
		if request.Opcode == dns.OpcodeUpdate {
			return nil, nil
		}
		done, err := transfer.read(z.Name, answer.Answer)
		if err != nil {
			return nil, err
		}
		if done {
			return transfer.addresses, nil
		}
	}
}

type addressTransfer struct {
	opened    bool
	addresses []*dns.A
}

func (t *addressTransfer) read(zone string, records []dns.RR) (bool, error) {
	for i, rr := range records {
		if soa, ok := rr.(*dns.SOA); ok && strings.EqualFold(soa.Hdr.Name, dns.Fqdn(zone)) {
			if !t.opened {
				t.opened = true
				continue
			}
			if i == len(records)-1 {
				return true, nil
			}
		}
		if !t.opened || rr.Header().Rrtype == dns.TypeSOA {
			return false, fail(protocol.CodeInternal, "invalid zone transfer for %s", zone)
		}
		if a, ok := rr.(*dns.A); ok {
			t.addresses = append(t.addresses, a)
		}
	}
	return false, nil
}
