// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package rfc2136

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/miekg/dns"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

// maxString is the longest string of a TXT record, in bytes.
const maxString = 255

// signerState is the private type BIND keeps a zone's signing state in.
const signerState = 65534

// signers are the types that the server writes itself: its DNSSEC signing, and its digest of the zone. The driver neither lists nor writes them.
var signers = map[uint16]bool{
	dns.TypeRRSIG: true, dns.TypeNSEC: true, dns.TypeNSEC3: true, dns.TypeNSEC3PARAM: true,
	dns.TypeDNSKEY: true, dns.TypeCDS: true, dns.TypeCDNSKEY: true, dns.TypeZONEMD: true, signerState: true,
}

// typeOf is the number of a type that a zone can hold and a caller may write.
func typeOf(name string) (uint16, error) {
	kind, known := dns.StringToType[name]
	if digits, numbered := strings.CutPrefix(name, "TYPE"); numbered && !known {
		n, err := strconv.ParseUint(digits, 10, 16)
		kind, known = uint16(n), err == nil && dns.Type(n).String() == name
	}
	// RFC 6895 keeps 128 to 255 for types that only queries and messages have.
	meta := kind == dns.TypeNone || kind == dns.TypeOPT || (kind >= 128 && kind <= 255)
	if !known || meta || signers[kind] {
		return 0, sdk.Errorf(sdk.Unsupported, "the driver can't write the record type %s", name)
	}
	return kind, nil
}

// fromDNS gives a set with no values when it holds a text that is not UTF-8.
func fromDNS(k setKey, rrs []dns.RR) *adiv1.RecordSet {
	set := &adiv1.RecordSet{Name: k.name, Type: dns.Type(k.kind).String(), Ttl: rrs[0].Header().Ttl}
	for _, rr := range rrs {
		value := ""
		switch r := rr.(type) {
		case *dns.TXT:
			value = unescape(strings.Join(r.Txt, ""))
			if !utf8.ValidString(value) {
				set.Values = nil
				return set
			}
		case *dns.RFC3597:
			value = strings.TrimSpace(fmt.Sprintf(`\# %d %s`, len(r.Rdata)/2, r.Rdata))
		default:
			value = undot(strings.TrimPrefix(rr.String(), rr.Header().String()))
		}
		set.Values = append(set.Values, value)
	}
	return set
}

// toDNS converts a set in the schema's form, which the SDK has checked.
func toDNS(set *adiv1.RecordSet) ([]dns.RR, error) {
	name := dns.Fqdn(set.GetName())
	rrs := make([]dns.RR, 0, len(set.GetValues()))
	for _, value := range set.GetValues() {
		if set.GetType() == "TXT" {
			header := dns.RR_Header{Name: name, Rrtype: dns.TypeTXT, Class: dns.ClassINET, Ttl: set.GetTtl()}
			rrs = append(rrs, &dns.TXT{Hdr: header, Txt: split(value)})
			continue
		}
		// NewRR takes a host name with no trailing dot as fully qualified.
		rr, err := dns.NewRR(fmt.Sprintf("%s %d IN %s %s", name, set.GetTtl(), set.GetType(), value))
		if err == nil && rr != nil {
			rr, err = onWire(rr)
		}
		if err != nil || rr == nil {
			return nil, sdk.Errorf(sdk.InvalidArgument, "%s %s: %q is not a value of this type", set.GetType(), set.GetName(), value)
		}
		rrs = append(rrs, rr)
	}
	return rrs, nil
}

// normal gives a change with its values as a server's answer spells them, so they compare with what a zone holds.
func normal(change *adiv1.Change) (*adiv1.Change, error) {
	switch c := change.GetChange().(type) {
	case *adiv1.Change_Create:
		set, err := normalSet(c.Create)
		return &adiv1.Change{Change: &adiv1.Change_Create{Create: set}}, err
	case *adiv1.Change_Delete:
		set, err := normalSet(c.Delete)
		return &adiv1.Change{Change: &adiv1.Change_Delete{Delete: set}}, err
	case *adiv1.Change_Update_:
		from, err := normalSet(c.Update.GetFrom())
		if err != nil {
			return nil, err
		}
		to, err := normalSet(c.Update.GetTo())
		return &adiv1.Change{Change: &adiv1.Change_Update_{Update: &adiv1.Change_Update{From: from, To: to}}}, err
	}
	return change, nil
}

func normalSet(set *adiv1.RecordSet) (*adiv1.RecordSet, error) {
	rrs, err := toDNS(set)
	if err != nil {
		return nil, err
	}
	values := fromDNS(setKey{}, rrs).GetValues()
	slices.Sort(values)
	return &adiv1.RecordSet{Name: set.GetName(), Type: set.GetType(), Ttl: set.GetTtl(), Values: slices.Compact(values)}, nil
}

// onWire is a record as it is read from a message, which spells some data in another way than a zone file may.
func onWire(rr dns.RR) (dns.RR, error) {
	message := make([]byte, dns.MaxMsgSize)
	end, err := dns.PackRR(rr, message, 0, nil, false)
	if err != nil {
		return nil, err
	}
	read, _, err := dns.UnpackRR(message[:end], 0)
	return read, err
}

// split cuts a text into a TXT record's strings, in the escaped form the DNS library packs.
func split(text string) []string {
	var parts []string
	for len(text) > maxString {
		parts, text = append(parts, escape(text[:maxString])), text[maxString:]
	}
	return append(parts, escape(text))
}

func escape(text string) string { return strings.ReplaceAll(text, `\`, `\\`) }

// unescape gives the bytes of a text in which \DDD is a byte in decimal and \X is X.
func unescape(text string) string {
	var out strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] == '\\' && i+1 < len(text) {
			i++
			if i+3 <= len(text) {
				if code, err := strconv.ParseUint(text[i:i+3], 10, 8); err == nil {
					out.WriteByte(byte(code))
					i += 2
					continue
				}
			}
		}
		out.WriteByte(text[i])
	}
	return out.String()
}

// undot takes the trailing dot off each host name in a record's data. A dot in quotes, or one that is the root, stays.
func undot(data string) string {
	var out strings.Builder
	quoted := false
	for i := 0; i < len(data); i++ {
		switch c := data[i]; {
		case c == '\\' && i+1 < len(data):
			out.WriteByte(c)
			i++
		case c == '"':
			quoted = !quoted
		case c == '.' && !quoted && i > 0 && data[i-1] != ' ' && (i+1 == len(data) || data[i+1] == ' '):
			continue
		}
		out.WriteByte(data[i])
	}
	return out.String()
}
