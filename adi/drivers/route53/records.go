// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package route53

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
	"golang.org/x/sync/errgroup"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

const (
	// pageSize is the most sets Route 53 lists in one answer.
	pageSize = 300
	// parallel is how many single sets are read at once, below Route 53's 10 requests a second.
	parallel = 5
	// maxRecords and maxCharacters are Route 53's limits on the records of a batch and on the length of their values.
	maxRecords    = 1000
	maxCharacters = 32000
	// maxString is the longest string of a TXT record, in bytes.
	maxString = 255
)

func (p *provider) Records(ctx context.Context, name string) ([]*adiv1.RecordSet, error) {
	zone, err := p.find(ctx, name)
	if err != nil {
		return nil, err
	}
	listed, err := p.list(ctx, name, zone)
	if err != nil {
		return nil, err
	}
	sets := make([]*adiv1.RecordSet, 0, len(listed))
	for _, held := range group(listed) {
		sets = append(sets, held.set)
	}
	return sets, nil
}

// list gives every set of a zone as Route 53 has it.
func (p *provider) list(ctx context.Context, name string, zone hostedZone) ([]types.ResourceRecordSet, error) {
	var sets []types.ResourceRecordSet
	for pager := route53.NewListResourceRecordSetsPaginator(p.dns, &route53.ListResourceRecordSetsInput{HostedZoneId: &zone.id}); pager.HasMorePages(); {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, failed(err, "listing the records of %s", name)
		}
		sets = append(sets, page.ResourceRecordSets...)
	}
	return sets, nil
}

type key struct{ name, kind string }

func keyOf(set *adiv1.RecordSet) key { return key{set.GetName(), set.GetType()} }

// holding is the set under one name and type, in the schema's form and as Route 53 has it.
type holding struct {
	set *adiv1.RecordSet
	raw types.ResourceRecordSet
}

// group joins the sets that share a name and type, which a routing policy tells apart, into one with no values.
func group(listed []types.ResourceRecordSet) map[key]holding {
	held := make(map[key]holding, len(listed))
	for _, raw := range listed {
		set := fromAWS(raw)
		held[keyOf(set)] = holding{set, raw}
	}
	return held
}

// read gives the sets that changes are about, with the fewest calls: the whole zone, or each set alone.
func (p *provider) read(ctx context.Context, name string, zone hostedZone, changes []*adiv1.Change) (map[key]holding, error) {
	if pages := (zone.sets + pageSize - 1) / pageSize; pages <= len(changes) {
		listed, err := p.list(ctx, name, zone)
		return group(listed), err
	}
	sets := make([][]types.ResourceRecordSet, len(changes))
	reads, ctx := errgroup.WithContext(ctx)
	reads.SetLimit(parallel)
	for i, change := range changes {
		reads.Go(func() error {
			target := sdk.Target(change)
			// The list starts at the set, or after where it would be.
			page, err := p.dns.ListResourceRecordSets(ctx, &route53.ListResourceRecordSetsInput{
				HostedZoneId: &zone.id, StartRecordName: &target.Name, StartRecordType: types.RRType(target.GetType()), MaxItems: aws.Int32(1),
			})
			if err != nil {
				return failed(err, "reading %s %s", target.GetType(), target.GetName())
			}
			sets[i] = page.ResourceRecordSets
			return nil
		})
	}
	err := reads.Wait()
	return group(slices.Concat(sets...)), err
}

// Apply sends the changes as one batch, which Route 53 makes as a whole or not at all. It deletes each set exactly as it
// was read, so a set that changed since fails the batch.
func (p *provider) Apply(ctx context.Context, name string, changes []*adiv1.Change) error {
	zone, err := p.find(ctx, name)
	if err != nil {
		return err
	}
	for _, change := range changes {
		if set := sdk.Target(change); !slices.Contains(types.RRType("").Values(), types.RRType(set.GetType())) {
			return sdk.Errorf(sdk.Unsupported, "%s: Route 53 has no record type %s", set.GetName(), set.GetType())
		}
	}
	planned, err := p.plan(ctx, name, zone, changes)
	if err != nil {
		return err
	}
	if planned.records > maxRecords || planned.characters > maxCharacters {
		return sdk.Errorf(sdk.InvalidArgument, "the batch writes and replaces %d records of %d characters, and Route 53 takes %d and %d at once: send fewer changes at a time",
			planned.records, planned.characters, maxRecords, maxCharacters)
	}
	err = p.send(ctx, zone, planned)
	if !answered(err, "InvalidChangeBatch") {
		return failed(err, "changing the records of %s", name)
	}
	refusal := sdk.AsError(failed(err, "changing the records of %s", name))
	again, err := p.plan(ctx, name, zone, changes)
	switch {
	case err == nil && len(again.changes) == 0:
		// An earlier try of the same request got through, and its answer was lost.
		return nil
	case err == nil && again.equal(planned):
		if strings.Contains(refusal.Message, besideCNAME) {
			refusal.Code = sdk.Conflict
		}
		return refusal
	case err != nil && sdk.AsError(err).Code != sdk.Conflict:
		return err
	}
	changed := sdk.Errorf(sdk.Conflict, "the records of %s changed during the call: %s", name, refusal.Message)
	changed.Retryable = true
	return changed
}

// besideCNAME is in Route 53's messages for a CNAME that would share its name, and for a set that would share a CNAME's.
const besideCNAME = "with the same DNS name"

// plan reads what the changes are about and works out the batch that makes them.
func (p *provider) plan(ctx context.Context, name string, zone hostedZone, changes []*adiv1.Change) (batch, error) {
	held, err := p.read(ctx, name, zone, changes)
	if err != nil {
		return batch{}, err
	}
	var deletes, creates []types.ResourceRecordSet
	for _, change := range changes {
		current, exists := held[keyOf(sdk.Target(change))]
		step, err := sdk.Decide(current.set, change)
		if err != nil {
			return batch{}, err
		}
		if exists && step != (sdk.Step{}) {
			deletes = append(deletes, current.raw)
		}
		if step.Put != nil {
			creates = append(creates, toAWS(step.Put))
		}
	}
	var planned batch
	for _, set := range deletes {
		planned.add(types.ChangeActionDelete, set)
	}
	for _, set := range creates {
		planned.add(types.ChangeActionCreate, set)
	}
	return planned, nil
}

// batch is the changes of one request, and what counts towards its limits.
type batch struct {
	changes             []types.Change
	records, characters int
}

func sizeOf(set types.ResourceRecordSet) (records, characters int) {
	for _, record := range set.ResourceRecords {
		characters += utf8.RuneCountInString(aws.ToString(record.Value))
	}
	return max(len(set.ResourceRecords), 1), characters
}

func (b *batch) fits(set types.ResourceRecordSet) bool {
	records, characters := sizeOf(set)
	return b.records+records <= maxRecords && b.characters+characters <= maxCharacters
}

func (b *batch) add(action types.ChangeAction, set types.ResourceRecordSet) {
	records, characters := sizeOf(set)
	b.records, b.characters = b.records+records, b.characters+characters
	b.changes = append(b.changes, types.Change{Action: action, ResourceRecordSet: &set})
}

// equal says whether two batches delete and create the same sets.
func (b batch) equal(other batch) bool {
	return slices.EqualFunc(b.changes, other.changes, func(x, y types.Change) bool {
		a, b := x.ResourceRecordSet, y.ResourceRecordSet
		return x.Action == y.Action && aws.ToString(a.Name) == aws.ToString(b.Name) && a.Type == b.Type && aws.ToInt64(a.TTL) == aws.ToInt64(b.TTL) &&
			slices.EqualFunc(a.ResourceRecords, b.ResourceRecords, func(x, y types.ResourceRecord) bool { return aws.ToString(x.Value) == aws.ToString(y.Value) })
	})
}

func (p *provider) send(ctx context.Context, zone hostedZone, b batch) error {
	if len(b.changes) == 0 {
		return nil
	}
	_, err := p.dns.ChangeResourceRecordSets(ctx, &route53.ChangeResourceRecordSetsInput{HostedZoneId: &zone.id, ChangeBatch: &types.ChangeBatch{Changes: b.changes}})
	return err
}

// fromAWS gives a set with no values for an alias, for one of several that a routing policy chooses from, and for a text
// that is not UTF-8.
func fromAWS(raw types.ResourceRecordSet) *adiv1.RecordSet {
	set := &adiv1.RecordSet{Name: plainName(aws.ToString(raw.Name)), Type: string(raw.Type), Ttl: uint32(min(max(aws.ToInt64(raw.TTL), 0), math.MaxUint32))}
	if raw.AliasTarget != nil || raw.SetIdentifier != nil {
		return set
	}
	values := make([]string, 0, len(raw.ResourceRecords))
	for _, record := range raw.ResourceRecords {
		value := aws.ToString(record.Value)
		if raw.Type == types.RRTypeTxt {
			value = unquote(value)
		}
		if !utf8.ValidString(value) {
			return set
		}
		values = append(values, value)
	}
	set.Values = values
	return set
}

// toAWS converts a set in the schema's form, which the SDK has checked.
func toAWS(set *adiv1.RecordSet) types.ResourceRecordSet {
	raw := types.ResourceRecordSet{Name: aws.String(set.GetName()), Type: types.RRType(set.GetType()), TTL: aws.Int64(int64(set.GetTtl()))}
	for _, value := range set.GetValues() {
		if raw.Type == types.RRTypeTxt {
			value = quote(value)
		}
		raw.ResourceRecords = append(raw.ResourceRecords, types.ResourceRecord{Value: &value})
	}
	return raw
}

// plainName is a name Route 53 gives, with no trailing dot and its escapes undone, unless that is not UTF-8.
func plainName(name string) string {
	name = strings.TrimSuffix(name, ".")
	var plain strings.Builder
	for rest := name; rest != ""; {
		var char byte
		char, rest = unescape(rest)
		plain.WriteByte(char)
	}
	if !utf8.ValidString(plain.String()) {
		return name
	}
	return plain.String()
}

// unescape reads one byte, which is itself, a backslash and the byte, or a backslash and its three octal digits.
func unescape(text string) (char byte, rest string) {
	if text[0] != '\\' || len(text) == 1 {
		return text[0], text[1:]
	}
	if len(text) >= 4 {
		if octal, err := strconv.ParseUint(text[1:4], 8, 8); err == nil {
			return byte(octal), text[4:]
		}
	}
	return text[1], text[2:]
}

// unquote joins the quoted strings of a TXT value.
func unquote(value string) string {
	var text strings.Builder
	for quoted := false; value != ""; {
		switch {
		case value[0] == '"':
			quoted, value = !quoted, value[1:]
		case !quoted && (value[0] == ' ' || value[0] == '\t'):
			value = value[1:]
		default:
			var char byte
			char, value = unescape(value)
			text.WriteByte(char)
		}
	}
	return text.String()
}

// quote writes a text as a TXT value's strings.
func quote(text string) string {
	var value strings.Builder
	value.WriteByte('"')
	for i := range len(text) {
		if i > 0 && i%maxString == 0 {
			value.WriteString(`" "`)
		}
		switch char := text[i]; {
		case char == '"' || char == '\\':
			value.WriteByte('\\')
			value.WriteByte(char)
		case char < ' ' || char > '~':
			value.WriteByte('\\')
			value.WriteString(strconv.FormatUint(uint64(char)+0o1000, 8)[1:])
		default:
			value.WriteByte(char)
		}
	}
	value.WriteByte('"')
	return value.String()
}
