// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// dnsUpdateLimit bounds one dynamic update, and dnsUpdateTry the wait for one answer to it.
const (
	dnsUpdateLimit = 5 * time.Second
	dnsUpdateTry   = time.Second
)

// tsigFudge is how far apart, in seconds, the signer's and the server's clocks may be.
const tsigFudge = 300

// The DNS types, classes and opcode of an update of TXT and A records signed with TSIG (RFC 2136, RFC 8945).
const (
	dnsTypeA     = 1
	dnsTypeSOA   = 6
	dnsTypeTXT   = 16
	dnsTypeTSIG  = 250
	dnsClassIN   = 1
	dnsClassNone = 254
	dnsClassAny  = 255
	dnsUpdate    = 5
)

// dnsZone is a zone of a DNS service and the TSIG key that updates it.
type dnsZone struct {
	At      netip.AddrPort
	Name    string
	KeyName string
	// Secret is the key's secret in base64.
	Secret string
}

// addTXT adds a TXT record with one value to the zone.
func (z dnsZone) addTXT(ctx context.Context, name, value string) error {
	return z.update(ctx, name, txtRecord(name, value, dnsClassIN, 60))
}

// removeTXT removes a name's TXT record of one value from the zone.
func (z dnsZone) removeTXT(ctx context.Context, name, value string) error {
	return z.update(ctx, name, txtRecord(name, value, dnsClassNone, 0))
}

// pointNames has each name hold one A record of an address, in place of those it held, or none when the address is the
// zero one.
func pointNames(ctx context.Context, z dnsZone, names []string, to netip.Addr) error {
	var changes [][]byte
	for _, name := range names {
		changes = append(changes, dnsRecord(name, dnsTypeA, dnsClassAny, 0, nil))
		if to.IsValid() {
			changes = append(changes, dnsRecord(name, dnsTypeA, dnsClassIN, 60, to.AsSlice()))
		}
	}
	return z.update(ctx, strings.Join(names, ", "), changes...)
}

// update sends a signed update of what is named, again when no answer comes: an update repeated changes nothing.
func (z dnsZone) update(ctx context.Context, named string, changes ...[]byte) error {
	secret, err := base64.StdEncoding.DecodeString(z.Secret)
	if err != nil {
		return fail(protocol.CodeInternal, "the record holds no valid TSIG secret for the zone %s", z.Name)
	}
	var id [2]byte
	_, _ = rand.Read(id[:])
	message := signTSIG(zoneUpdate(binary.BigEndian.Uint16(id[:]), z.Name, changes), z.KeyName, secret, time.Now())
	ctx, cancel := context.WithTimeout(ctx, dnsUpdateLimit)
	defer cancel()
	for {
		answer, err := exchange(ctx, z.At, message)
		if err == nil {
			if rcode := answer[3] & 0x0f; rcode != 0 {
				return fail(protocol.CodeInternal, "the DNS service on %s refused the update of %s: response code %d", z.At, named, rcode)
			}
			return nil
		}
		if ctx.Err() != nil {
			return fail(protocol.CodeInternal, "the DNS service on %s did not answer the update of %s: %v", z.At, named, err)
		}
	}
}

// exchange sends a DNS message over UDP and reads the answer to it.
func exchange(ctx context.Context, at netip.AddrPort, message []byte) ([]byte, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "udp4", at.String())
	if err != nil {
		return nil, pause(ctx, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(dnsUpdateTry))
	if _, err := conn.Write(message); err != nil {
		return nil, pause(ctx, err)
	}
	answer := make([]byte, 4096)
	n, err := conn.Read(answer)
	if err != nil {
		return nil, pause(ctx, err)
	}
	if n < 12 || answer[0] != message[0] || answer[1] != message[1] || answer[2]&0x80 == 0 {
		return nil, pause(ctx, errors.New("the answer is not one to the update"))
	}
	return answer[:n], nil
}

// pause waits a moment before another try, and answers why the last one failed.
func pause(ctx context.Context, err error) error {
	select {
	case <-ctx.Done():
	case <-time.After(100 * time.Millisecond):
	}
	return err
}

// dnsName is a domain name in wire format, uncompressed.
func dnsName(name string) []byte {
	var b []byte
	for label := range strings.SplitSeq(strings.TrimSuffix(strings.ToLower(name), "."), ".") {
		b = append(b, byte(len(label)))
		b = append(b, label...)
	}
	return append(b, 0)
}

// dnsRecord is a resource record in wire format.
func dnsRecord(name string, kind, class uint16, ttl uint32, data []byte) []byte {
	b := dnsName(name)
	b = binary.BigEndian.AppendUint16(b, kind)
	b = binary.BigEndian.AppendUint16(b, class)
	b = binary.BigEndian.AppendUint32(b, ttl)
	b = binary.BigEndian.AppendUint16(b, uint16(len(data)))
	return append(b, data...)
}

// txtRecord is a change of one TXT record; class says whether it adds or removes the value.
func txtRecord(name, value string, class uint16, ttl uint32) []byte {
	return dnsRecord(name, dnsTypeTXT, class, ttl, append([]byte{byte(len(value))}, value...))
}

// zoneUpdate is an unsigned update of a zone: no prerequisite, and the changes in their order.
func zoneUpdate(id uint16, zone string, changes [][]byte) []byte {
	var b []byte
	for _, v := range []uint16{id, dnsUpdate << 11, 1, 0, uint16(len(changes)), 0} {
		b = binary.BigEndian.AppendUint16(b, v)
	}
	b = append(b, dnsName(zone)...)
	b = binary.BigEndian.AppendUint16(b, dnsTypeSOA)
	b = binary.BigEndian.AppendUint16(b, dnsClassIN)
	return slices.Concat(b, slices.Concat(changes...))
}

// signTSIG signs a message that carries no additional record with a TSIG key.
func signTSIG(message []byte, keyName string, secret []byte, now time.Time) []byte {
	algorithm := dnsName(protocol.TSIGAlgorithm)
	signed := binary.BigEndian.AppendUint64(nil, uint64(now.Unix()))[2:] // 48 bits
	signed = binary.BigEndian.AppendUint16(signed, tsigFudge)
	noError := []byte{0, 0, 0, 0} // no error, no other data

	mac := hmac.New(sha256.New, secret)
	mac.Write(message)
	mac.Write(dnsName(keyName))
	mac.Write(binary.BigEndian.AppendUint16(nil, dnsClassAny))
	mac.Write([]byte{0, 0, 0, 0}) // the TTL
	mac.Write(algorithm)
	mac.Write(signed)
	mac.Write(noError)
	sum := mac.Sum(nil)

	data := append(algorithm, signed...)
	data = binary.BigEndian.AppendUint16(data, uint16(len(sum)))
	data = append(data, sum...)
	data = append(data, message[:2]...)
	data = append(data, noError...)
	out := append(append([]byte{}, message...), dnsRecord(keyName, dnsTypeTSIG, dnsClassAny, 0, data)...)
	binary.BigEndian.PutUint16(out[10:], 1)
	return out
}
