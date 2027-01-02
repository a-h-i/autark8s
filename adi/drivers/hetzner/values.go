// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"unicode/utf8"
)

func valueOf(kind, raw string) (string, bool) {
	switch kind {
	case "TXT":
		v, ok := unquote(raw)
		return v, ok && utf8.ValidString(v)
	case "A", "AAAA":
		addr, err := netip.ParseAddr(raw)
		if err != nil {
			return "", false
		}
		return addr.String(), true
	case "CNAME", "NS", "PTR", "MX", "SRV":
		if raw == "." || strings.HasSuffix(raw, " .") {
			return raw, true
		}
		return strings.ToLower(strings.TrimSuffix(raw, ".")), true
	}
	return raw, true
}

func wire(kind, value string) string {
	switch kind {
	case "TXT":
		return quote(value)
	case "CNAME", "NS", "PTR", "MX", "SRV":
		if !strings.HasSuffix(value, ".") {
			return value + "."
		}
	}
	return value
}

func unquote(raw string) (text string, whole bool) {
	if !strings.Contains(raw, `"`) {
		return raw, true
	}
	var joined strings.Builder
	quoted := false
	for i := 0; i < len(raw); i++ {
		char := raw[i]
		switch {
		case char == '"':
			quoted = !quoted
		case !quoted && char != ' ' && char != '\t':
			return "", false
		case !quoted:
		case char != '\\':
			joined.WriteByte(char)
		case i+1 < len(raw) && (raw[i+1] < '0' || raw[i+1] > '9'):
			i++
			joined.WriteByte(raw[i])
		case i+3 < len(raw):
			code, err := strconv.ParseUint(raw[i+1:i+4], 10, 8)
			if err != nil {
				return "", false
			}
			joined.WriteByte(byte(code))
			i += 3
		default:
			return "", false
		}
	}
	return joined.String(), !quoted
}

func quote(text string) string {
	var quoted strings.Builder
	quoted.WriteByte('"')
	for i := range len(text) {
		if i > 0 && i%255 == 0 {
			quoted.WriteString(`" "`)
		}
		switch char := text[i]; {
		case char == '"' || char == '\\':
			quoted.WriteByte('\\')
			quoted.WriteByte(char)
		case char < ' ' || char > '~':
			fmt.Fprintf(&quoted, `\%03d`, char)
		default:
			quoted.WriteByte(char)
		}
	}
	quoted.WriteByte('"')
	return quoted.String()
}
