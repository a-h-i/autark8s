// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cloudflare

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

// auto is the TTL Cloudflare writes for its own choice, which is autoTTL.
const (
	auto    = 1
	autoTTL = 300
)

// writable are the types the driver writes.
var writable = []string{"A", "AAAA", "CAA", "CNAME", "MX", "NS", "PTR", "SRV", "TXT"}

func (p *provider) Records(ctx context.Context, name string) ([]*adiv1.RecordSet, error) {
	z, err := p.api.find(ctx, name)
	if err != nil {
		return nil, err
	}
	held, err := p.held(ctx, z)
	if err != nil {
		return nil, err
	}
	sets := make([]*adiv1.RecordSet, 0, len(held))
	for _, h := range held {
		sets = append(sets, h.set)
	}
	return sets, nil
}

// Apply sends the changes as one batch, which Cloudflare makes as a whole or not at all.
func (p *provider) Apply(ctx context.Context, name string, changes []*adiv1.Change) error {
	for _, change := range changes {
		if set := sdk.Target(change); !slices.Contains(writable, set.GetType()) {
			return sdk.Errorf(sdk.Unsupported, "%s: the driver can't write the record type %s", set.GetName(), set.GetType())
		}
	}
	z, err := p.api.find(ctx, name)
	if err != nil {
		return err
	}
	planned, err := p.plan(ctx, z, changes)
	if err != nil || planned.size() == 0 {
		return err
	}
	err = p.api.send(ctx, z, planned)
	if err == nil {
		return nil
	}
	refused := sdk.AsError(failed(err, "changing %d records of %s", planned.size(), name))
	if refused.Code != sdk.Conflict {
		return refused
	}
	again, err := p.plan(ctx, z, changes)
	switch {
	case err == nil && again.size() == 0:
		// Another call made the same changes meanwhile.
		return nil
	case err == nil && reflect.DeepEqual(again, planned):
		return refused
	case err != nil && sdk.AsError(err).Code != sdk.Conflict:
		return err
	}
	changed := sdk.Errorf(sdk.Conflict, "the records of %s changed during the call: %s", name, refused.Message)
	changed.Retryable = true
	return changed
}

type key struct{ name, kind string }

// holding is the set under one name and type, and its records as Cloudflare has them. Cloudflare treats the whole set as
// proxied when one record is.
type holding struct {
	set     *adiv1.RecordSet
	records []record
	// values are the records' own, in their order.
	values          []string
	proxied, locked bool
}

// held reads a zone. A set with a locked record, or with a text that is not UTF-8, has no values.
func (p *provider) held(ctx context.Context, z zone) (map[key]*holding, error) {
	records, err := p.api.list(ctx, z)
	if err != nil {
		return nil, err
	}
	held := map[key]*holding{}
	for _, r := range records {
		k := key{strings.ToLower(r.Name), r.Type}
		h := held[k]
		if h == nil {
			h = &holding{set: &adiv1.RecordSet{Name: k.name, Type: k.kind, Ttl: ttlOf(r)}}
			held[k] = h
		}
		h.records, h.values = append(h.records, r), append(h.values, valueOf(r))
		h.set.Ttl = min(h.set.Ttl, ttlOf(r))
		h.proxied, h.locked = h.proxied || r.Proxied, h.locked || r.Meta.ReadOnly
	}
	for _, h := range held {
		if h.proxied {
			h.set.Ttl = autoTTL
		}
		if !h.locked && !slices.ContainsFunc(h.values, func(value string) bool { return !utf8.ValidString(value) }) {
			h.set.Values = h.values
		}
	}
	return held, nil
}

func ttlOf(r record) uint32 {
	if r.Proxied || r.TTL == auto {
		return autoTTL
	}
	return r.TTL
}

// plan reads the zone and works out the batch that makes the changes.
func (p *provider) plan(ctx context.Context, z zone, changes []*adiv1.Change) (batch, error) {
	held, err := p.held(ctx, z)
	if err != nil {
		return batch{}, err
	}
	var planned batch
	for _, change := range changes {
		target := sdk.Target(change)
		current := held[key{target.GetName(), target.GetType()}]
		if current == nil {
			current = &holding{}
		}
		step, err := sdk.Decide(current.set, change)
		switch {
		case err != nil && current.locked:
			return batch{}, sdk.Errorf(sdk.Conflict, "%s %s: %s", target.GetType(), target.GetName(), lockedAdvice)
		case err != nil:
			return batch{}, err
		case step.Delete:
			for _, r := range current.records {
				planned.Deletes = append(planned.Deletes, deletion{r.ID})
			}
		case step.Put != nil:
			if err := planned.put(current, step.Put); err != nil {
				return batch{}, err
			}
		}
	}
	return planned, nil
}

// put makes a set what is wanted. It changes the records there are before it makes or deletes any, as a record keeps its
// proxy status, comment and tags only while it exists.
func (b *batch) put(current *holding, want *adiv1.RecordSet) error {
	if want.GetTtl() == auto {
		return sdk.Errorf(sdk.InvalidArgument, "%s %s: Cloudflare has no TTL of 1 second", want.GetType(), want.GetName())
	}
	if current.proxied && want.GetTtl() != autoTTL {
		return sdk.Errorf(sdk.Conflict, "%s %s is proxied by Cloudflare, which gives it a TTL of %d; it can't have %d", want.GetType(), want.GetName(), autoTTL, want.GetTtl())
	}
	missing := slices.Clone(want.GetValues())
	var spare []record
	for i, r := range current.records {
		at := slices.Index(missing, current.values[i])
		if at < 0 {
			spare = append(spare, r)
			continue
		}
		missing = slices.Delete(missing, at, at+1)
		if ttlOf(r) != want.GetTtl() {
			b.Patches = append(b.Patches, patch{ID: r.ID, TTL: want.GetTtl()})
		}
	}
	for i, value := range missing {
		written, err := contentOf(want.GetType(), value)
		if err != nil {
			return sdk.Errorf(sdk.InvalidArgument, "%s %s: %q %v", want.GetType(), want.GetName(), value, err)
		}
		if i >= len(spare) {
			made := post{Name: want.GetName(), Type: want.GetType(), TTL: want.GetTtl(), content: written}
			if current.proxied {
				// Without it, the set is no longer proxied once its older records go.
				made.Proxied, made.TTL = true, auto
			}
			b.Posts = append(b.Posts, made)
			continue
		}
		changed := patch{ID: spare[i].ID, content: written}
		if ttlOf(spare[i]) != want.GetTtl() {
			changed.TTL = want.GetTtl()
		}
		b.Patches = append(b.Patches, changed)
	}
	for _, r := range spare[min(len(missing), len(spare)):] {
		b.Deletes = append(b.Deletes, deletion{r.ID})
	}
	return nil
}

// valueOf gives a record's value in the schema's form, or as Cloudflare writes it when the driver can't read it.
func valueOf(r record) string {
	switch r.Type {
	case "A", "AAAA":
		if address, err := netip.ParseAddr(r.Content); err == nil {
			return address.String()
		}
	case "CNAME", "NS", "PTR":
		return host(r.Content)
	case "MX":
		return fmt.Sprintf("%d %s", r.Priority, host(r.Content))
	case "SRV":
		var parts srvData
		if err := json.Unmarshal(r.Data, &parts); err == nil {
			return fmt.Sprintf("%d %d %d %s", parts.Priority, parts.Weight, parts.Port, host(parts.Target))
		}
	case "CAA":
		var parts caaData
		if err := json.Unmarshal(r.Data, &parts); err == nil {
			return fmt.Sprintf(`%d %s "%s"`, parts.Flags, strings.ToLower(parts.Tag), parts.Value)
		}
	case "TXT":
		return unquote(r.Content)
	}
	return r.Content
}

// contentOf writes a value in the schema's form, which the SDK has checked, as Cloudflare takes it.
func contentOf(kind, value string) (content, error) {
	switch kind {
	case "TXT":
		return content{Content: quote(value)}, nil
	case "MX":
		var priority uint16
		var target string
		_, err := fmt.Sscan(value, &priority, &target)
		return content{Content: target, Priority: &priority}, err
	case "SRV":
		var parts srvData
		_, err := fmt.Sscan(value, &parts.Priority, &parts.Weight, &parts.Port, &parts.Target)
		return content{Data: parts}, err
	case "CAA":
		var parts caaData
		_, err := fmt.Sscanf(value, "%d %s %q", &parts.Flags, &parts.Tag, &parts.Value)
		return content{Data: parts}, err
	}
	return content{Content: value}, nil
}

// host gives a host name in lower case with no trailing dot. The root is a dot alone.
func host(name string) string {
	if name == "." {
		return name
	}
	return strings.ToLower(strings.TrimSuffix(name, "."))
}

// unquote joins the quoted strings of a TXT record's content. A content with no quotes is the text itself.
func unquote(raw string) string {
	if !strings.HasPrefix(raw, `"`) {
		return raw
	}
	var text strings.Builder
	quoted := false
	for i := 0; i < len(raw); i++ {
		switch char := raw[i]; {
		case char == '"':
			quoted = !quoted
		case char == '\\' && i+1 < len(raw):
			i++
			if i+3 <= len(raw) {
				if code, err := strconv.ParseUint(raw[i:i+3], 10, 8); err == nil {
					text.WriteByte(byte(code))
					i += 2
					continue
				}
			}
			text.WriteByte(raw[i])
		case quoted:
			text.WriteByte(char)
		}
	}
	return text.String()
}

// quote writes a text as one quoted string, in which \DDD is a byte in decimal. Cloudflare splits one that is too long.
func quote(text string) string {
	var quoted strings.Builder
	quoted.WriteByte('"')
	for i := range len(text) {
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
