// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/a-h-i/autark8s/adi/sdk"
)

func valueOf(zone, kind, raw string) (string, bool) {
	switch kind {
	case "TXT":
		v, ok := unquote(raw)
		return v, ok && utf8.ValidString(v)
	case "CNAME", "NS", "PTR", "MX", "SRV":
		fields := strings.Fields(raw)
		if len(fields) == 0 {
			return "", false
		}
		last := len(fields) - 1
		switch {
		case fields[last] == "@":
			fields[last] = zone
		case !strings.HasSuffix(fields[last], "."):
			fields[last] += "." + zone
		}
		raw = strings.Join(fields, " ")
	}
	v, err := sdk.CanonicalValue(kind, raw)
	return v, err == nil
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
