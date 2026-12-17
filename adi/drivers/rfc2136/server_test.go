// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package rfc2136

import (
	"encoding/base64"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"
)

const (
	zone    = "example.com"
	keyName = "driver"
	// stranger is a key the server knows, with no right on any zone.
	stranger = "stranger"
)

// secret is the made-up secret of every key of the fake.
var secret = encoded("sentinel-tsig-secret")

func encoded(text string) string { return base64.StdEncoding.EncodeToString([]byte(text)) }

// keys are the names of the keys that may transfer and update every zone, by their algorithm.
var keys = map[string]string{
	"hmac-sha256": keyName + "-sha256", "hmac-sha384": keyName + "-sha384", "hmac-sha512": keyName,
}

// nameServer is a fake primary server: zone transfers as RFC 5936 has them, updates as RFC 2136 does, and TSIG as
// RFC 8945 does. The zones' contents hold no SOA record.
type nameServer struct {
	address net.Addr

	mu    sync.Mutex
	zones map[string]contents
	// updates counts the updates that were applied.
	updates int
	// beforeUpdate runs before an update is judged.
	beforeUpdate func(z contents)
	// bare makes it answer NOTAUTH with no TSIG record for a zone it doesn't serve and for a key it doesn't take, as Knot
	// and PowerDNS do.
	bare bool
	// answer, when set, replaces the server's answer to a request.
	answer func(w dns.ResponseWriter, request *dns.Msg) (answered bool)
}

func serve(t *testing.T, zones ...string) *nameServer {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &nameServer{address: listener.Addr(), zones: map[string]contents{}}
	for _, name := range zones {
		s.zones[dns.Fqdn(name)] = contents{}
		s.put(name, name+". 3600 IN NS ns."+name+".")
	}
	server := &dns.Server{
		Listener: listener, Handler: s,
		TsigSecret:    map[string]string{stranger + ".": secret},
		MsgAcceptFunc: func(dns.Header) dns.MsgAcceptAction { return dns.MsgAccept },
	}
	for _, name := range keys {
		server.TsigSecret[name+"."] = secret
	}
	stopped := make(chan error, 1)
	go func() { stopped <- server.ActivateAndServe() }()
	t.Cleanup(func() {
		_ = listener.Close()
		<-stopped
	})
	return s
}

// put adds records to a zone as its operator would.
func (s *nameServer) put(zone string, records ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, record := range records {
		s.zones[dns.Fqdn(zone)].add(must(dns.NewRR(record)))
	}
}

func (s *nameServer) get(zone, name string, kind uint16) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return texts(s.zones[dns.Fqdn(zone)][setKey{dns.Fqdn(name), kind}])
}

func must(rr dns.RR, err error) dns.RR {
	if err != nil {
		panic(err)
	}
	return rr
}

// data is a record's data as text.
func data(rr dns.RR) string {
	if unnamed, ok := rr.(*dns.RFC3597); ok {
		return unnamed.Rdata
	}
	return strings.TrimPrefix(rr.String(), rr.Header().String())
}

func texts(rrs []dns.RR) []string {
	var all []string
	for _, rr := range rrs {
		all = append(all, data(rr))
	}
	slices.Sort(all)
	return all
}

func (s *nameServer) ServeDNS(w dns.ResponseWriter, request *dns.Msg) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.answer != nil && s.answer(w, request) {
		return
	}
	signature := request.IsTsig()
	reply := new(dns.Msg).SetReply(request)
	name := dns.CanonicalName(request.Question[0].Name)
	if signature == nil {
		s.query(reply, name)
		_ = w.WriteMsg(reply)
		return
	}
	if _, served := s.zones[name]; s.bare && (!served || w.TsigStatus() != nil || signature.Hdr.Name == stranger+".") {
		reply.Rcode = dns.RcodeNotAuth
		_ = w.WriteMsg(reply)
		return
	}
	reply.SetTsig(signature.Hdr.Name, signature.Algorithm, fudge, time.Now().Unix())
	if problem := w.TsigStatus(); problem != nil {
		reply.Rcode = dns.RcodeNotAuth
		reply.IsTsig().Error = map[error]uint16{dns.ErrSecret: dns.RcodeBadKey, dns.ErrKeyAlg: dns.RcodeBadKey, dns.ErrTime: dns.RcodeBadTime, dns.ErrSig: dns.RcodeBadSig}[problem]
		_ = w.WriteMsg(reply)
		return
	}
	z, served := s.zones[name]
	switch {
	case !served:
		reply.Rcode = dns.RcodeNotAuth
	case signature.Hdr.Name == stranger+".":
		reply.Rcode = dns.RcodeRefused
	case request.Opcode == dns.OpcodeUpdate:
		if s.beforeUpdate != nil {
			s.beforeUpdate(z)
		}
		if reply.Rcode = z.expected(request.Answer); reply.Rcode == dns.RcodeSuccess {
			z.update(name, request.Ns)
			s.updates++
		}
	case request.Question[0].Qtype == dns.TypeAXFR:
		s.transfer(w, request, name, z)
		return
	default:
		reply.Rcode = dns.RcodeNotImplemented
	}
	_ = w.WriteMsg(reply)
}

func soaOf(zone string) dns.RR {
	return must(dns.NewRR(zone + " 3600 IN SOA ns." + zone + " hostmaster." + zone + " 1 2 3 4 5"))
}

// query answers an unsigned question for a SOA record, from the closest zone that holds the name.
func (s *nameServer) query(reply *dns.Msg, name string) {
	reply.Rcode = dns.RcodeRefused
	if reply.Question[0].Qtype != dns.TypeSOA {
		return
	}
	for i, end := 0, false; !end; i, end = dns.NextLabel(name, i) {
		if _, served := s.zones[name[i:]]; !served {
			continue
		}
		reply.Rcode, reply.Authoritative = dns.RcodeSuccess, true
		if i == 0 {
			reply.Answer = []dns.RR{soaOf(name)}
		} else {
			reply.Rcode, reply.Ns = dns.RcodeNameError, []dns.RR{soaOf(name[i:])}
		}
		return
	}
}

// transfer answers in several messages, the SOA record first and last.
func (s *nameServer) transfer(w dns.ResponseWriter, request *dns.Msg, name string, z contents) {
	soa := soaOf(name)
	records := []dns.RR{soa}
	for _, rrs := range z {
		records = append(records, rrs...)
	}
	parts := slices.Collect(slices.Chunk(append(records, soa), 20))
	// Out stops receiving when the client is gone, so the channel holds every part.
	messages := make(chan *dns.Envelope, len(parts))
	for _, part := range parts {
		messages <- &dns.Envelope{RR: part}
	}
	close(messages)
	_ = new(dns.Transfer).Out(w, request, messages)
}

func keyOf(rr dns.RR) setKey {
	return setKey{dns.CanonicalName(rr.Header().Name), rr.Header().Rrtype}
}

// expected judges an update's prerequisites: RFC 2136, section 3.2.
func (c contents) expected(prerequisites []dns.RR) int {
	values := contents{}
	for _, rr := range prerequisites {
		k := keyOf(rr)
		switch rr.Header().Class {
		case dns.ClassANY:
			if len(c[k]) == 0 {
				return dns.RcodeNXRrset
			}
		case dns.ClassNONE:
			if len(c[k]) > 0 {
				return dns.RcodeYXRrset
			}
		default:
			values[k] = append(values[k], rr)
		}
	}
	for k, rrs := range values {
		if !slices.Equal(texts(rrs), texts(c[k])) {
			return dns.RcodeNXRrset
		}
	}
	return dns.RcodeSuccess
}

// update makes an update's changes in their order: RFC 2136, section 3.4.2.
func (c contents) update(zone string, changes []dns.RR) {
	for _, rr := range changes {
		k := keyOf(rr)
		switch rr.Header().Class {
		case dns.ClassANY:
			if k != (setKey{zone, dns.TypeNS}) && k.kind != dns.TypeSOA {
				delete(c, k)
			}
		case dns.ClassINET:
			c.add(rr)
		}
	}
}

// add ignores a CNAME beside another set, and another set beside a CNAME, as RFC 2136 has a server do.
func (c contents) add(rr dns.RR) {
	k := keyOf(rr)
	for other := range maps.Keys(c) {
		if other.name == k.name && other.kind != k.kind && (other.kind == dns.TypeCNAME || k.kind == dns.TypeCNAME) {
			return
		}
	}
	if k.kind == dns.TypeCNAME {
		delete(c, k)
	}
	kept := slices.DeleteFunc(c[k], func(old dns.RR) bool { return data(old) == data(rr) })
	for _, old := range kept {
		old.Header().Ttl = rr.Header().Ttl
	}
	c[k] = append(kept, rr)
}
