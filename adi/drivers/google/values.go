// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package google

import (
	"cmp"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"google.golang.org/protobuf/proto"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
)

// inOneSpelling gives a change whose values are spelt as a list's are, so that equal records compare as equal.
func inOneSpelling(change *adiv1.Change) *adiv1.Change {
	change = proto.CloneOf(change)
	for _, set := range []*adiv1.RecordSet{change.GetCreate(), change.GetDelete(), change.GetUpdate().GetFrom(), change.GetUpdate().GetTo()} {
		if set == nil {
			continue
		}
		for i, value := range set.Values {
			set.Values[i] = spelling(set.GetType(), value)
		}
		slices.Sort(set.Values)
		set.Values = slices.Compact(set.Values)
	}
	return change
}

// spelling writes a value in one way of the several a zone file and Cloud DNS have for it: host names in lower case with
// no trailing dot, digests in lower case in one piece, and a service's parameters with no needless quotes, in the order of
// their keys.
func spelling(kind, value string) string {
	value = withHost(kind, value, func(host string) string {
		if host == "." {
			return host
		}
		return strings.ToLower(strings.TrimSuffix(host, "."))
	})
	switch fields := fieldsOf(value); kind {
	case "DS", "TLSA":
		return strings.ToLower(joinFrom(fields, 3))
	case "SSHFP":
		return strings.ToLower(joinFrom(fields, 2))
	case "IPSECKEY":
		return joinFrom(fields, 4)
	case "HTTPS", "SVCB":
		if len(fields) > 2 {
			parameters := fields[2:]
			for i, parameter := range parameters {
				parameters[i] = parameterSpelling(parameter)
			}
			slices.SortStableFunc(parameters, func(a, b string) int { return cmp.Compare(parameterNumber(a), parameterNumber(b)) })
		}
		return strings.Join(fields, " ")
	case "NAPTR":
		for i := 2; i < min(5, len(fields)); i++ {
			if !strings.HasPrefix(fields[i], `"`) {
				fields[i] = `"` + fields[i] + `"`
			}
		}
		return strings.Join(fields, " ")
	}
	return value
}

// joinFrom writes the fields after the first n, which are one digest or key, in one piece.
func joinFrom(fields []string, n int) string {
	if len(fields) <= n {
		return strings.Join(fields, " ")
	}
	return strings.Join(append(slices.Clone(fields[:n]), strings.Join(fields[n:], "")), " ")
}

// parameters are the keys of a service's parameters by number (RFC 9460).
var parameters = []string{"mandatory", "alpn", "no-default-alpn", "port", "ipv4hint", "ech", "ipv6hint"}

func parameterNumber(parameter string) int {
	key, _, _ := strings.Cut(parameter, "=")
	if number := slices.Index(parameters, key); number >= 0 {
		return number
	}
	if number, err := strconv.Atoi(strings.TrimPrefix(key, "key")); err == nil {
		return number
	}
	return len(parameters)
}

func parameterSpelling(parameter string) string {
	key, value, has := strings.Cut(parameter, "=")
	key = strings.ToLower(key)
	if !has {
		return key
	}
	if bare := strings.Trim(value, `"`); bare != "" && !strings.ContainsAny(bare, ` "\;()`) {
		value = bare
	}
	if key == "ipv6hint" {
		addresses := strings.Split(value, ",")
		for i, text := range addresses {
			if address, err := netip.ParseAddr(text); err == nil {
				addresses[i] = address.String()
			}
		}
		value = strings.Join(addresses, ",")
	}
	return key + "=" + value
}

// withHost changes the host name in a record's data, when its type has one.
func withHost(kind, data string, change func(string) string) string {
	fields, at := fieldsOf(data), 0
	switch kind {
	case "ALIAS", "CNAME", "NS", "PTR":
	case "HTTPS", "MX", "SVCB":
		at = 1
	case "IPSECKEY":
		// The gateway is an address, or none, but for this type of it.
		if at = 3; len(fields) < 2 || fields[1] != "3" {
			return data
		}
	case "SRV":
		at = 3
	case "NAPTR":
		at = 5
	default:
		return data
	}
	if at >= len(fields) {
		return data
	}
	fields[at] = change(fields[at])
	return strings.Join(fields, " ")
}

// fieldsOf splits a record's data at the spaces outside its quotes.
func fieldsOf(data string) []string {
	quoted, escaped := false, false
	return strings.FieldsFunc(data, func(r rune) bool {
		if r == '"' && !escaped {
			quoted = !quoted
		}
		escaped = r == '\\' && !escaped
		return r == ' ' && !quoted
	})
}
