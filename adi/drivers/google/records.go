// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package google

import (
	"context"
	"math"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/sync/errgroup"
	"google.golang.org/api/dns/v1"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

// types are the record types Cloud DNS takes in a public zone.
var types = []string{
	"A", "AAAA", "ALIAS", "CAA", "CNAME", "DNSKEY", "DS", "HTTPS", "IPSECKEY", "MX", "NAPTR", "NS", "PTR", "SPF", "SRV", "SSHFP", "SVCB", "TLSA", "TXT",
}

// parallel is how many sets a batch reads at once. Cloud DNS refuses many calls at the same time.
const parallel = 8

func (p *provider) Records(ctx context.Context, name string) ([]*adiv1.RecordSet, error) {
	zone, err := p.findZone(ctx, name)
	if err != nil {
		return nil, err
	}
	var sets []*adiv1.RecordSet
	err = p.dns.ResourceRecordSets.List(p.ProjectID, zone.Name).Pages(ctx, func(page *dns.ResourceRecordSetsListResponse) error {
		for _, set := range page.Rrsets {
			sets = append(sets, fromGoogle(set))
		}
		return nil
	})
	return sets, failed(err, "listing the records of %s", name)
}

// Apply makes the batch as one change of Cloud DNS, which takes all of it or nothing. Where a set is no longer as it was
// read, it reads the sets again: what is there by then is right, in conflict, or takes another change.
func (p *provider) Apply(ctx context.Context, name string, changes []*adiv1.Change) error {
	for _, change := range changes {
		if set := sdk.Target(change); !slices.Contains(types, set.GetType()) {
			return sdk.Errorf(sdk.Unsupported, "%s: Cloud DNS has no record type %s", set.GetName(), set.GetType())
		}
	}
	zone, err := p.findZone(ctx, name)
	if err != nil {
		return err
	}
	var refused *dns.Change
	for {
		change, err := p.plan(ctx, zone.Name, changes)
		if err != nil || len(change.Additions)+len(change.Deletions) == 0 {
			return err
		}
		_, err = p.dns.Changes.Create(p.ProjectID, zone.Name, change).Context(ctx).Do()
		if !changedMeanwhile(err) || reflect.DeepEqual(change, refused) {
			return failed(err, "changing the records of %s", name)
		}
		refused = change
	}
}

// changedMeanwhile says whether a change was refused for what the zone holds.
func changedMeanwhile(err error) bool {
	return hasStatus(err, http.StatusNotFound, http.StatusConflict, http.StatusPreconditionFailed)
}

// plan reads the sets the changes are about and works out what to write.
func (p *provider) plan(ctx context.Context, zone string, changes []*adiv1.Change) (*dns.Change, error) {
	existing := make([]*dns.ResourceRecordSet, len(changes))
	reads, readCtx := errgroup.WithContext(ctx)
	reads.SetLimit(parallel)
	for i, change := range changes {
		reads.Go(func() (err error) {
			existing[i], err = p.recordSet(readCtx, zone, sdk.Target(change))
			return err
		})
	}
	if err := reads.Wait(); err != nil {
		return nil, err
	}
	planned := &dns.Change{}
	for i, change := range changes {
		var current *adiv1.RecordSet
		if existing[i] != nil {
			current = fromGoogle(existing[i])
		}
		step, err := sdk.Decide(current, change)
		if err != nil {
			return nil, err
		}
		if existing[i] != nil && step != (sdk.Step{}) {
			planned.Deletions = append(planned.Deletions, deletion(existing[i]))
		}
		if step.Put != nil {
			planned.Additions = append(planned.Additions, toGoogle(step.Put))
		}
	}
	return planned, nil
}

// recordSet reads the set with the name and type of another, or nil when there is none.
func (p *provider) recordSet(ctx context.Context, zone string, like *adiv1.RecordSet) (*dns.ResourceRecordSet, error) {
	found, err := p.dns.ResourceRecordSets.List(p.ProjectID, zone).Name(like.GetName() + ".").Type(like.GetType()).Context(ctx).Do()
	if err != nil {
		return nil, failed(err, "reading %s %s", like.GetType(), like.GetName())
	}
	if len(found.Rrsets) == 0 {
		return nil, nil
	}
	return found.Rrsets[0], nil
}

// deletion is a set as a change deletes it: exactly as Cloud DNS gave it, without what only Cloud DNS writes.
func deletion(set *dns.ResourceRecordSet) *dns.ResourceRecordSet {
	return &dns.ResourceRecordSet{
		Name: set.Name, Type: set.Type, Ttl: set.Ttl, Rrdatas: set.Rrdatas, RoutingPolicy: set.RoutingPolicy, ForceSendFields: []string{"Ttl"},
	}
}

// fromGoogle gives a set with no values for a routing policy, and for a text that is not UTF-8.
func fromGoogle(set *dns.ResourceRecordSet) *adiv1.RecordSet {
	converted := &adiv1.RecordSet{Name: set.Name, Type: set.Type, Ttl: uint32(min(max(set.Ttl, 0), math.MaxUint32))}
	for _, data := range set.Rrdatas {
		if set.Type == "TXT" {
			data = textOf(data)
			if !utf8.ValidString(data) {
				converted.Values = nil
				return converted
			}
		}
		converted.Values = append(converted.Values, withHost(set.Type, data, func(host string) string {
			if host == "." {
				return host
			}
			return strings.TrimSuffix(host, ".")
		}))
	}
	return converted
}

// toGoogle converts a set in the schema's form, which the SDK has checked.
func toGoogle(set *adiv1.RecordSet) *dns.ResourceRecordSet {
	converted := &dns.ResourceRecordSet{Name: set.GetName() + ".", Type: set.GetType(), Ttl: int64(set.GetTtl())}
	for _, value := range set.GetValues() {
		if set.GetType() == "TXT" {
			value = textData(value)
		}
		converted.Rrdatas = append(converted.Rrdatas, withHost(set.GetType(), value, func(host string) string {
			return strings.TrimSuffix(host, ".") + "."
		}))
	}
	return converted
}

// withHost changes the host name in a record's data, when its type has one.
func withHost(kind, data string, change func(string) string) string {
	fields := strings.Fields(data)
	at := len(fields) - 1
	switch kind {
	case "ALIAS", "CNAME", "MX", "NAPTR", "NS", "PTR", "SRV":
	case "HTTPS", "SVCB":
		at = min(at, 1)
	default:
		return data
	}
	if at < 0 {
		return data
	}
	fields[at] = change(fields[at])
	return strings.Join(fields, " ")
}

// maxString is the longest string of a TXT record, in bytes.
const maxString = 255

// textData writes a text as a zone file does: in quoted strings, with a byte that is not printable ASCII as \DDD.
func textData(text string) string {
	var data strings.Builder
	data.WriteByte('"')
	for i, b := range []byte(text) {
		if i > 0 && i%maxString == 0 {
			data.WriteString(`" "`)
		}
		switch {
		case b == '"' || b == '\\':
			data.WriteByte('\\')
			data.WriteByte(b)
		case b < ' ' || b > '~':
			digits := strconv.Itoa(int(b))
			data.WriteString(`\` + strings.Repeat("0", 3-len(digits)) + digits)
		default:
			data.WriteByte(b)
		}
	}
	data.WriteByte('"')
	return data.String()
}

// textOf reads the text of a TXT record's data, whose strings may be quoted or not.
func textOf(data string) string {
	var text []byte
	quoted := false
	for i := 0; i < len(data); i++ {
		switch c := data[i]; {
		case c == '"':
			quoted = !quoted
		case c == ' ' && !quoted:
		case c == '\\' && i+1 < len(data):
			if i+3 < len(data) {
				if code, err := strconv.ParseUint(data[i+1:i+4], 10, 8); err == nil {
					text = append(text, byte(code))
					i += 3
					continue
				}
			}
			i++
			text = append(text, data[i])
		default:
			text = append(text, c)
		}
	}
	return string(text)
}
