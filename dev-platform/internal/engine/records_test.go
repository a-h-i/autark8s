// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

func TestRecordRefusals(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.mustZone("dev", "lab")
	for name, reason := range map[string]string{
		"s3": "s3 service", "bucket.s3": "s3 service", "oidc": "oidc service", "registry": "registry service", "acme": "acme service",
		"ns": "reserved for the name server", "ns.lab": "reserved for the name server", "ns.lab." + devSuffix: "reserved for the name server",
		"outside.internal": "not under",
	} {
		for _, remove := range []bool{false, true} {
			var err error
			if remove {
				_, err = w.client.RemoveRecord(t.Context(), "dev", name)
			} else {
				_, err = w.client.AddRecord(t.Context(), "dev", name, "198.51.100.21")
			}
			if err == nil || !strings.Contains(err.Error(), reason) {
				t.Errorf("%s remove=%v: %v", name, remove, err)
			}
		}
	}
	for _, address := range []string{"", "::1", "::ffff:198.51.100.21", "host"} {
		if _, err := w.client.AddRecord(t.Context(), "dev", "api", address); err == nil || !strings.Contains(err.Error(), "IPv4") {
			t.Errorf("%q: %v", address, err)
		}
	}
}

func TestRecordsFromDNS(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.mustZone("dev", "lab")
	serveRecordZones(t, w)
	ctx := t.Context()
	for _, want := range []bool{true, false} {
		result, err := w.client.AddRecord(ctx, "dev", "api.lab", "198.51.100.21")
		if err != nil || result.Changed != want || result.Name != "api."+labZone {
			t.Fatalf("add: %v %v", result, err)
		}
	}
	if _, err := w.client.AddRecord(ctx, "dev", "api.lab", "198.51.100.22"); err == nil || !strings.Contains(err.Error(), "api."+labZone+" already points") {
		t.Errorf("replace: %v", err)
	}
	if _, err := w.client.AddRecord(ctx, "dev", "alias.lab", "198.51.100.22"); err == nil || !strings.Contains(err.Error(), "alias."+labZone+" is an alias") {
		t.Errorf("alias: %v", err)
	}
	if _, err := w.client.AddRecord(ctx, "dev", "raced.lab", "198.51.100.22"); err == nil || !strings.Contains(err.Error(), "raced."+labZone+" changed during the update: try again") {
		t.Errorf("concurrent change: %v", err)
	}
	if got, err := w.client.AddRecord(ctx, "dev", "external", "198.51.100.2"); err != nil || got.Changed {
		t.Errorf("multiple: %v", err)
	}
	want := []protocol.Record{{Name: "api." + labZone, Address: "198.51.100.21"}, {Name: "external." + devSuffix, Address: "198.51.100.2"}, {Name: "external." + devSuffix, Address: "198.51.100.3"}}
	if got, err := w.client.Records(ctx, "dev"); err != nil || !slices.Equal(got, want) {
		t.Fatalf("list: %v %v", got, err)
	}
	notices := 0
	client := w.client.OnNothingRemoved(func() { notices++ })
	for i, want := range []bool{true, false} {
		result, err := client.RemoveRecord(ctx, "dev", "api.lab")
		if err != nil || result.Changed != want || result.Name != "api."+labZone || notices != i {
			t.Fatalf("remove: %v %v, %d notices", result, err, notices)
		}
	}
	if _, err := w.client.RemoveRecord(ctx, "dev", "external"); err == nil || !strings.Contains(err.Error(), "external."+devSuffix+" changed during the update: try again") {
		t.Errorf("concurrent change before a removal: %v", err)
	}
	if got, err := w.client.RemoveRecord(ctx, "dev", "external"); err != nil || !got.Changed || !slices.Equal(got.Removed, []string{"198.51.100.2", "198.51.100.3"}) {
		t.Errorf("remove all: %v %v", got, err)
	}
	if _, err := w.client.AddRecord(ctx, "dev", "bare.lab", "198.51.100.21"); err == nil || !strings.Contains(err.Error(), "cannot verify") {
		t.Errorf("unsigned update: %v", err)
	}
	w.mustZone("dev", "unsigned")
	if got, err := w.client.Records(ctx, "dev"); err == nil || !strings.Contains(err.Error(), dns.ErrNoSig.Error()) || len(got) != 0 {
		t.Errorf("unsigned transfer: %v %v", got, err)
	}
	if _, err := w.client.StopService(ctx, "dev", protocol.ServiceDNS); err != nil {
		t.Fatal(err)
	}
	if _, err := w.client.Records(ctx, "dev"); err == nil || !strings.Contains(err.Error(), "autark8s-dev service start dns --namespace dev") {
		t.Errorf("stopped: %v", err)
	}
}

func serveRecordZones(t *testing.T, w *world) {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	w.engine.services.RecordServer = func(namespaceRecord) netip.AddrPort { return listener.Addr().(*net.TCPAddr).AddrPort() }

	var mu sync.Mutex
	var added *dns.A
	// The first removal of external finds other addresses than the engine read.
	raced := false
	server := &dns.Server{
		Listener: listener, TsigSecret: map[string]string{"dev.": w.showDNS("dev").Key.Secret},
		MsgAcceptFunc: func(dns.Header) dns.MsgAcceptAction { return dns.MsgAccept },
		Handler: dns.HandlerFunc(func(rw dns.ResponseWriter, req *dns.Msg) {
			mu.Lock()
			defer mu.Unlock()
			if req.IsTsig() == nil || rw.TsigStatus() != nil {
				t.Error("unsigned or invalid request")
				return
			}
			zone := req.Question[0].Name
			if zone == "unsigned."+devSuffix+"." {
				_ = rw.WriteMsg(new(dns.Msg).SetReply(req))
				return
			}
			if req.Question[0].Qtype == dns.TypeAXFR {
				soa := &dns.SOA{Hdr: dns.RR_Header{Name: zone, Rrtype: dns.TypeSOA, Class: dns.ClassINET}, Ns: "ns." + zone, Mbox: "hostmaster." + zone}
				records := []dns.RR{soa}
				if zone == devSuffix+"." {
					for _, label := range []string{"ns", "acme", "bucket.s3", "old.lab"} {
						records = append(records, &dns.A{Hdr: dns.RR_Header{Name: label + "." + zone, Rrtype: dns.TypeA, Class: dns.ClassINET}, A: net.ParseIP("198.51.100.1")})
					}
					for _, ip := range []string{"198.51.100.3", "198.51.100.2"} {
						records = append(records, &dns.A{Hdr: dns.RR_Header{Name: "external." + zone, Rrtype: dns.TypeA, Class: dns.ClassINET}, A: net.ParseIP(ip)})
					}
				} else {
					records = append(records, &dns.CNAME{Hdr: dns.RR_Header{Name: "alias." + zone, Rrtype: dns.TypeCNAME, Class: dns.ClassINET}, Target: "target." + zone})
					if added != nil {
						records = append(records, added)
					}
				}
				parts := make(chan *dns.Envelope, 2)
				parts <- &dns.Envelope{RR: records}
				parts <- &dns.Envelope{RR: []dns.RR{soa}}
				close(parts)
				if err := new(dns.Transfer).Out(rw, req, parts); err != nil {
					t.Error(err)
				}
				return
			}
			reply := new(dns.Msg).SetReply(req)
			reply.SetTsig("dev.", dns.HmacSHA256, 300, time.Now().Unix())
			if req.Ns[0].Header().Name == "bare."+labZone+"." {
				_ = rw.WriteMsg(new(dns.Msg).SetReply(req))
				return
			}
			if zone == devSuffix+"." && req.Ns[0].Header().Name == "external."+zone {
				if len(req.Answer) != 2 || req.Ns[0].Header().Class != dns.ClassANY || req.Ns[0].Header().Rrtype != dns.TypeA {
					t.Error("wrong multi-address removal")
				}
				if !raced {
					raced = true
					reply.Rcode = dns.RcodeNXRrset
				}
			} else if zone != labZone+"." || len(req.Ns) != 1 || req.Ns[0].Header().Rrtype != dns.TypeA {
				t.Error("update outside lab or not one A record")
			} else if req.Ns[0].Header().Class == dns.ClassANY {
				if len(req.Answer) != 1 || added == nil || !dns.IsDuplicate(added, req.Answer[0]) {
					t.Error("removal without the exact previous address")
				}
				added = nil
			} else {
				if len(req.Answer) != 2 || req.Answer[0].Header().Class != dns.ClassNONE || req.Answer[1].Header().Rrtype != dns.TypeCNAME {
					t.Error("missing add prerequisites")
				}
				if req.Ns[0].Header().Name == "raced."+zone {
					reply.Rcode = dns.RcodeYXRrset
				} else {
					added = req.Ns[0].(*dns.A)
				}
			}
			if err := rw.WriteMsg(reply); err != nil {
				t.Error(err)
			}
		}),
	}
	go func() {
		if err := server.ActivateAndServe(); err != nil {
			t.Error(err)
		}
	}()
	t.Cleanup(func() { _ = server.Shutdown() })
}
