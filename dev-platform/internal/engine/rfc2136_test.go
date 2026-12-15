// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package engine

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// updatedZone is a DNS server of one zone that takes updates of TXT records signed with its key, and checks each as
// RFC 8945 says a server does.
type updatedZone struct {
	dnsZone
	mu  sync.Mutex
	txt map[string][]string
	a   map[string]netip.Addr
	// drop is how many updates to leave unanswered.
	drop int
}

func newUpdatedZone(t *testing.T, name string) *updatedZone {
	t.Helper()
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	z := &updatedZone{dnsZone: dnsZone{At: conn.LocalAddr().(*net.UDPAddr).AddrPort(), Name: name, KeyName: "dev", Secret: newTSIGSecret()},
		txt: map[string][]string{}, a: map[string]netip.Addr{}}
	go func() {
		buffer := make([]byte, 4096)
		for {
			n, from, err := conn.ReadFrom(buffer)
			if err != nil {
				return
			}
			message := slices.Clone(buffer[:n])
			if rcode, answered := z.take(message); answered {
				_, _ = conn.WriteTo(append(message[:2], 0x80|dnsUpdate<<3, rcode, 0, 0, 0, 0, 0, 0, 0, 0), from)
			}
		}
	}()
	return z
}

// wire reads a DNS message.
type wire struct {
	b  []byte
	at int
}

func (w *wire) take(n int) []byte {
	w.at += n
	return w.b[w.at-n : w.at]
}

func (w *wire) u16() uint16 { return binary.BigEndian.Uint16(w.take(2)) }

func (w *wire) name() string {
	var labels []string
	for {
		n := int(w.take(1)[0])
		if n == 0 {
			return strings.Join(labels, ".")
		}
		labels = append(labels, string(w.take(n)))
	}
}

// take applies one update, and answers its response code.
func (z *updatedZone) take(message []byte) (rcode byte, answered bool) {
	const refused, notAuth = 5, 9
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.drop > 0 {
		z.drop--
		return 0, false
	}
	w := &wire{b: message, at: 12}
	zone := w.name()
	w.take(4)
	type change struct {
		name        string
		kind, class uint16
		data        []byte
	}
	var changes []change
	for range binary.BigEndian.Uint16(message[8:]) {
		c := change{name: w.name(), kind: w.u16(), class: w.u16()}
		w.take(4)
		c.data = w.take(int(w.u16()))
		changes = append(changes, c)
	}
	unsigned := slices.Clone(message[:w.at])
	binary.BigEndian.PutUint16(unsigned[10:], 0)
	key := w.name()
	if w.u16() != dnsTypeTSIG {
		return refused, true
	}
	w.take(8)
	algorithm := w.name()
	signed := w.take(8)
	mac := w.take(int(w.u16()))
	secret, _ := base64.StdEncoding.DecodeString(z.Secret)
	sum := hmac.New(sha256.New, secret)
	sum.Write(slices.Concat(unsigned, dnsName(key), []byte{0, 255, 0, 0, 0, 0}, dnsName(algorithm), signed, []byte{0, 0, 0, 0}))
	seconds := binary.BigEndian.Uint64(append([]byte{0, 0}, signed[:6]...))
	if key != z.KeyName || algorithm != "hmac-sha256" || !hmac.Equal(mac, sum.Sum(nil)) || time.Since(time.Unix(int64(seconds), 0)).Abs() > time.Minute {
		return notAuth, true
	}
	for _, c := range changes {
		if zone != z.Name || !strings.HasSuffix(c.name, "."+zone) {
			return refused, true
		}
		switch {
		case c.kind == dnsTypeTXT && c.class == dnsClassIN:
			z.txt[c.name] = append(z.txt[c.name], string(c.data[1:1+c.data[0]]))
		case c.kind == dnsTypeTXT && c.class == dnsClassNone:
			z.txt[c.name] = slices.DeleteFunc(z.txt[c.name], func(v string) bool { return v == string(c.data[1:1+c.data[0]]) })
		case c.kind == dnsTypeA && c.class == dnsClassAny && len(c.data) == 0:
			delete(z.a, c.name)
		case c.kind == dnsTypeA && c.class == dnsClassIN && !z.a[c.name].IsValid():
			z.a[c.name], _ = netip.AddrFromSlice(c.data)
		default:
			return refused, true
		}
	}
	return 0, true
}

func (z *updatedZone) values(name string) []string {
	z.mu.Lock()
	defer z.mu.Unlock()
	return slices.Clone(z.txt[name])
}

func TestAnUpdateAddsAndRemovesOneValueWithTheZonesKey(t *testing.T) {
	ctx := context.Background()
	server := newUpdatedZone(t, "dev.internal")
	const name = "_acme-challenge.s3.dev.internal"
	for _, value := range []string{"one", "two"} {
		if err := server.addTXT(ctx, name, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := server.removeTXT(ctx, name, "one"); err != nil || !slices.Equal(server.values(name), []string{"two"}) {
		t.Errorf("the name holds %v, %v", server.values(name), err)
	}
	server.mu.Lock()
	server.drop = 1
	server.mu.Unlock()
	if err := server.addTXT(ctx, name, "three"); err != nil {
		t.Errorf("an update whose first packet was lost: %v", err)
	}
	other := server.dnsZone
	other.Secret = newTSIGSecret()
	if err := other.addTXT(ctx, name, "four"); err == nil || !strings.Contains(err.Error(), "response code 9") || strings.Contains(err.Error(), other.Secret) {
		t.Errorf("an update with another key: %v", err)
	}
	if err := server.addTXT(ctx, "_acme-challenge.ops.internal", "five"); err == nil || !strings.Contains(err.Error(), "response code 5") {
		t.Errorf("an update outside the zone: %v", err)
	}
}

func TestNamesPointToOneAddressUntilTheyPointNowhere(t *testing.T) {
	ctx := context.Background()
	server := newUpdatedZone(t, "dev.internal")
	names := []string{"s3.dev.internal", "*.s3.dev.internal"}
	held := func() []netip.Addr {
		server.mu.Lock()
		defer server.mu.Unlock()
		return []netip.Addr{server.a[names[0]], server.a[names[1]]}
	}
	for _, text := range []string{"198.51.100.1", "203.0.113.1", "203.0.113.1"} {
		to := netip.MustParseAddr(text)
		if err := pointNames(ctx, server.dnsZone, names, to); err != nil || !slices.Equal(held(), []netip.Addr{to, to}) {
			t.Errorf("pointed to %s the names hold %v, %v", to, held(), err)
		}
	}
	if err := pointNames(ctx, server.dnsZone, names, netip.Addr{}); err != nil || !slices.Equal(held(), make([]netip.Addr, 2)) {
		t.Errorf("pointed nowhere the names hold %v, %v", held(), err)
	}
}
