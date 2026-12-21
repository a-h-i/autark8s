// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package bridge

import (
	"encoding/base64"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
)

const challenge = "_acme-challenge.www.example.com"

// updates is the bridge's RFC 2136 server for a test.
type updates struct {
	address, network string
	files            Files
}

func secretOf(text string) string { return base64.StdEncoding.EncodeToString([]byte(text)) }

func serveUpdates(t *testing.T, network string, providers ...*provider) *updates {
	t.Helper()
	s := &updates{network: network, files: Files(t.TempDir())}
	named := map[string]*provider{}
	for _, p := range providers {
		named[p.name] = p
		write(t, filepath.Join(string(s.files), "tsig", p.name), secretOf("sentinel "+p.name)+"\n", 0o600)
	}
	servers, err := UpdateServers(t.Context(), "127.0.0.1:0", s.files, named)
	if err != nil {
		t.Fatal(err)
	}
	for _, server := range servers {
		if server.Net != network {
			continue
		}
		started := make(chan struct{})
		server.NotifyStartedFunc = func() { close(started) }
		stopped := make(chan error, 1)
		go func() { stopped <- server.ListenAndServe() }()
		<-started
		t.Cleanup(func() {
			_ = server.Shutdown()
			<-stopped
		})
		if network == "udp" {
			s.address = server.PacketConn.LocalAddr().String()
		} else {
			s.address = server.Listener.Addr().(*net.TCPAddr).String()
		}
	}
	return s
}

// signer is the key an update is signed with. An empty name leaves it unsigned.
type signer struct {
	name, secret, algorithm string
	// age is how long ago it signed.
	age time.Duration
}

func keyOf(provider string) signer {
	return signer{name: provider + ".", secret: secretOf("sentinel " + provider), algorithm: dns.HmacSHA512}
}

func txt(name, value string) dns.RR {
	return &dns.TXT{Hdr: dns.RR_Header{Name: dns.Fqdn(name), Rrtype: dns.TypeTXT, Class: dns.ClassINET, Ttl: 60}, Txt: []string{value}}
}

func insert(zone string, records ...dns.RR) *dns.Msg {
	m := new(dns.Msg).SetUpdate(dns.Fqdn(zone))
	m.Insert(records)
	return m
}

func remove(zone string, records ...dns.RR) *dns.Msg {
	m := new(dns.Msg).SetUpdate(dns.Fqdn(zone))
	m.Remove(records)
	return m
}

func (s *updates) send(t *testing.T, key signer, message *dns.Msg) string {
	t.Helper()
	c := &dns.Client{Net: s.network, Timeout: 10 * time.Second}
	if key.name != "" {
		c.TsigSecret = map[string]string{key.name: key.secret}
		message.SetTsig(key.name, key.algorithm, 300, time.Now().Add(-key.age).Unix())
	}
	reply, _, err := c.Exchange(message, s.address)
	if reply == nil {
		t.Fatal(err)
	}
	if err != nil && reply.Rcode != dns.RcodeNotAuth {
		t.Fatalf("the answer: %v", err)
	}
	return dns.RcodeToString[reply.Rcode]
}

func (s *updates) want(t *testing.T, want string, key signer, message *dns.Msg) {
	t.Helper()
	if got := s.send(t, key, message); got != want {
		t.Errorf("the answer is %s, not %s", got, want)
	}
}

func TestAChallengesLife(t *testing.T) {
	for _, network := range []string{"udp", "tcp"} {
		t.Run(network, func(t *testing.T) {
			a := newAccount()
			a.put(zone, challenge, "TXT", "someone else's")
			s := serveUpdates(t, network, a.provider("main", zone))
			s.want(t, "NOERROR", keyOf("main"), insert(zone, txt(challenge, "one")))
			s.want(t, "NOERROR", keyOf("main"), insert(zone, txt(challenge, "two"), txt("_acme-challenge.example.com", "three")))
			wantHeld(t, a, zone, challenge+" TXT one,someone else's,two", "_acme-challenge.example.com TXT three")
			s.want(t, "NOERROR", keyOf("main"), remove(zone, txt(challenge, "one")))
			s.want(t, "NOERROR", keyOf("main"), remove(zone, txt("_acme-challenge.example.com", "three")))
			s.want(t, "NOERROR", keyOf("main"), remove(zone, txt(challenge, "never there")))
			wantHeld(t, a, zone, challenge+" TXT someone else's,two")
		})
	}
}

func TestRefusedUpdates(t *testing.T) {
	main, second := newAccount(), newAccount()
	s := serveUpdates(t, "udp", main.provider("main", zone), second.provider("second", other))
	update := func() *dns.Msg { return insert(zone, txt(challenge, "value")) }
	prerequisite := update()
	prerequisite.NameNotUsed([]dns.RR{txt(challenge, "value")})
	wholeSet := new(dns.Msg).SetUpdate(dns.Fqdn(zone))
	wholeSet.RemoveRRset([]dns.RR{txt(challenge, "value")})
	address, err := dns.NewRR("www.example.com. 60 IN A 192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, want string
		key        signer
		message    *dns.Msg
	}{
		{"no signature", "REFUSED", signer{}, update()},
		{"a wrong secret", "NOTAUTH", signer{"main.", secretOf("wrong"), dns.HmacSHA512, 0}, update()},
		{"an unknown key", "NOTAUTH", signer{"stranger.", secretOf("sentinel main"), dns.HmacSHA512, 0}, update()},
		{"a weak algorithm", "NOTAUTH", signer{"main.", secretOf("sentinel main"), dns.HmacSHA1, 0}, update()},
		{"a signature from an hour ago", "NOTAUTH", signer{"main.", secretOf("sentinel main"), dns.HmacSHA512, time.Hour}, update()},
		{"another provider's zone", "REFUSED", keyOf("second"), update()},
		{"a name outside the zone", "NOTZONE", keyOf("main"), insert(zone, txt("www.example.org", "value"))},
		{"a name whose escaped dot looks like the zone's", "NOTZONE", keyOf("main"), insert(zone, txt(`evil\.example.com`, "value"))},
		{"a name in the zone with an escaped dot", "NOTZONE", keyOf("main"), insert(zone, txt(`evil\.www.example.com`, "value"))},
		{"a name that only ends like the zone", "NOTZONE", keyOf("main"), insert(zone, txt("www.notexample.com", "value"))},
		{"a name that is no challenge", "REFUSED", keyOf("main"), insert(zone, txt("www.example.com", "value"))},
		{"the zone's own name", "REFUSED", keyOf("main"), insert(zone, txt(zone, "v=spf1 -all"))},
		{"a name below a challenge", "REFUSED", keyOf("main"), insert(zone, txt("www._acme-challenge.example.com", "value"))},
		{"a sync ownership marker", "REFUSED", keyOf("main"), insert(zone, txt("_autark8s-a-www.example.com", "heritage=autark8s,cluster=other"))},
		{"a removal from a name that is no challenge", "REFUSED", keyOf("main"), remove(zone, txt("www.example.com", "value"))},
		{"another record type", "REFUSED", keyOf("main"), insert(zone, address)},
		{"a whole set's removal", "REFUSED", keyOf("main"), wholeSet},
		{"a prerequisite", "NOTIMP", keyOf("main"), prerequisite},
		{"a query", "NOTIMP", signer{}, new(dns.Msg).SetQuestion(dns.Fqdn(zone), dns.TypeSOA)},
	} {
		t.Run(c.name, func(t *testing.T) { s.want(t, c.want, c.key, c.message) })
	}
	for _, a := range []*account{main, second} {
		if lists, applies := a.calls(); lists+applies > 0 {
			t.Errorf("a driver was called: %d lists, %d applies", lists, applies)
		}
	}
}

func TestARemovalFromAnotherProvidersZoneSucceedsAndWritesNothing(t *testing.T) {
	main, second := newAccount(), newAccount()
	main.put(zone, challenge, "TXT", "value")
	s := serveUpdates(t, "udp", main.provider("main", zone), second.provider("second", other))
	log := logged(func() { s.want(t, "NOERROR", keyOf("second"), remove(zone, txt(challenge, "value"))) })
	wantHeld(t, main, zone, challenge+" TXT value")
	for _, says := range []string{"WARN", "nothing written", "zone=" + zone, "the zones of the provider second are " + other} {
		if !strings.Contains(log, says) {
			t.Errorf("the log does not say %q:\n%s", says, log)
		}
	}
}

func TestARotatedTSIGSecretCountsAtOnce(t *testing.T) {
	s := serveUpdates(t, "udp", newAccount().provider("main", zone))
	write(t, filepath.Join(string(s.files), "tsig", "main"), secretOf("rotated"), 0o600)
	s.want(t, "NOTAUTH", keyOf("main"), insert(zone, txt(challenge, "value")))
	s.want(t, "NOERROR", signer{"main.", secretOf("rotated"), dns.HmacSHA256, 0}, insert(zone, txt(challenge, "value")))
}

func TestASlowDriverAnswersARepeat(t *testing.T) {
	a := newAccount()
	a.delay = time.Second
	s := serveUpdates(t, "udp", a.provider("main", zone))
	started := time.Now()
	s.want(t, "SERVFAIL", keyOf("main"), insert(zone, txt(challenge, "value")))
	if took := time.Since(started); took >= 2*time.Second {
		t.Errorf("the answer took %v, longer than cert-manager waits", took)
	}
	time.Sleep(time.Second)
	s.want(t, "NOERROR", keyOf("main"), insert(zone, txt(challenge, "value")))
	if lists, applies := a.calls(); lists != 1 || applies != 1 {
		t.Errorf("the repeat ran the driver: %d lists, %d applies", lists, applies)
	}
}

func TestAFailedUpdateIsTriedAgain(t *testing.T) {
	a := newAccount()
	a.down = true
	s := serveUpdates(t, "udp", a.provider("main", zone))
	s.want(t, "SERVFAIL", keyOf("main"), insert(zone, txt(challenge, "value")))
	a.mu.Lock()
	a.down = false
	a.mu.Unlock()
	s.want(t, "NOERROR", keyOf("main"), insert(zone, txt(challenge, "value")))
	wantHeld(t, a, zone, challenge+" TXT value")
}

func TestASetThatChangesMeanwhileKeepsBothValues(t *testing.T) {
	a := newAccount()
	a.beforeApply = func() { a.put(zone, challenge, "TXT", "external") }
	s := serveUpdates(t, "udp", a.provider("main", zone))
	s.want(t, "NOERROR", keyOf("main"), insert(zone, txt(challenge, "value")))
	wantHeld(t, a, zone, challenge+" TXT external,value")
}

func TestUpdatesDuringARunGoTogetherInTheNext(t *testing.T) {
	a := newAccount()
	a.delay = 200 * time.Millisecond
	w := newUpdateServer(t.Context(), map[string]*provider{"main": a.provider("main", zone)}).writers["main"][zone]
	first := w.submit(text{challenge, "first"}, true, 60)
	time.Sleep(50 * time.Millisecond)
	var waiting []*textUpdate
	for _, name := range []string{"a.example.com", "b.example.com", "c.example.com"} {
		waiting = append(waiting, w.submit(text{name, "value"}, true, 60))
	}
	waiting = append(waiting, w.submit(text{"c.example.com", "value"}, false, 60), w.submit(text{challenge, "first"}, true, 60))
	for _, u := range append(waiting, first) {
		<-u.done
		if u.err != nil {
			t.Error(u.err)
		}
	}
	wantHeld(t, a, zone, challenge+" TXT first", "a.example.com TXT value", "b.example.com TXT value")
	if lists, applies := a.calls(); lists != 2 || applies != 2 {
		t.Errorf("the driver ran %d lists and %d applies, not 2 and 2", lists, applies)
	}
}

func TestASetADIcannotExpressIsLeftAlone(t *testing.T) {
	a := newAccount()
	a.sets[zone] = []*adiv1.RecordSet{{Name: challenge, Type: "TXT"}}
	s := serveUpdates(t, "udp", a.provider("main", zone))
	s.want(t, "SERVFAIL", keyOf("main"), insert(zone, txt(challenge, "value")))
	wantHeld(t, a, zone, challenge+" TXT ")
}
