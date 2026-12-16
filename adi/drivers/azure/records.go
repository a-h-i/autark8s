// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package azure

import (
	"context"
	"fmt"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/to"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/dns/armdns"
	"golang.org/x/sync/errgroup"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

// maxString is the longest string of a TXT record, in bytes.
const maxString = 255

func (p *provider) Records(ctx context.Context, zone string) ([]*adiv1.RecordSet, error) {
	var sets []*adiv1.RecordSet
	pager := p.records.NewListAllByDNSZonePager(p.ResourceGroup, zone, nil)
	for pager.More() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, failed(err, "listing the records of %s", zone)
		}
		for _, set := range page.Value {
			sets = append(sets, fromAzure(zone, set))
		}
	}
	return sets, nil
}

// parallel is how many calls to Azure a batch makes at once, so the largest one ends within its time limit.
const parallel = 16

// write is one call that a batch takes.
type write struct {
	set      *adiv1.RecordSet
	existing *armdns.RecordSet
	step     sdk.Step
}

// Apply reads and checks every set before it writes the first, so a conflict it can see beforehand changes nothing. A
// write that fails does not stop the others of its kind.
func (p *provider) Apply(ctx context.Context, zone string, changes []*adiv1.Change) error {
	if _, err := p.getZone(ctx, zone); err != nil {
		return err
	}
	writes := make([]write, len(changes))
	reads, readCtx := errgroup.WithContext(ctx)
	reads.SetLimit(parallel)
	for i, change := range changes {
		reads.Go(func() (err error) {
			writes[i], err = p.plan(readCtx, zone, change)
			return err
		})
	}
	if err := reads.Wait(); err != nil {
		return err
	}
	// The deletes end before the rest begins: a set of another type may take the name of a deleted one.
	for _, deletes := range []bool{true, false} {
		var group errgroup.Group
		group.SetLimit(parallel)
		for _, w := range writes {
			if w.step != (sdk.Step{}) && w.step.Delete == deletes {
				group.Go(func() error { return p.write(ctx, zone, w) })
			}
		}
		if err := group.Wait(); err != nil {
			return err
		}
	}
	return nil
}

// plan reads the set a change is about and works out what to write.
func (p *provider) plan(ctx context.Context, zone string, change *adiv1.Change) (write, error) {
	set := sdk.Target(change)
	if !slices.Contains(armdns.PossibleRecordTypeValues(), armdns.RecordType(set.GetType())) {
		return write{}, sdk.Errorf(sdk.Unsupported, "%s: Azure DNS has no record type %s", set.GetName(), set.GetType())
	}
	existing, err := p.recordSet(ctx, zone, set)
	if err != nil {
		return write{}, err
	}
	var current *adiv1.RecordSet
	if existing != nil {
		current = fromAzure(zone, existing)
	}
	step, err := sdk.Decide(current, change)
	return write{set, existing, step}, err
}

// recordSet reads the set with the name and type of another, or nil when there is none.
func (p *provider) recordSet(ctx context.Context, zone string, like *adiv1.RecordSet) (*armdns.RecordSet, error) {
	response, err := p.records.Get(ctx, p.ResourceGroup, zone, relative(zone, like.GetName()), armdns.RecordType(like.GetType()), nil)
	if err = failed(err, "reading %s %s", like.GetType(), like.GetName()); isNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &response.RecordSet, nil
}

// write makes one change, on the condition that the set is still as it was read.
func (p *provider) write(ctx context.Context, zone string, w write) error {
	name, kind := relative(zone, w.set.GetName()), armdns.RecordType(w.set.GetType())
	var err error
	if w.step.Delete {
		_, err = p.records.Delete(ctx, p.ResourceGroup, zone, name, kind, &armdns.RecordSetsClientDeleteOptions{IfMatch: w.existing.Etag})
	} else {
		properties := toAzure(w.step.Put)
		options := &armdns.RecordSetsClientCreateOrUpdateOptions{IfNoneMatch: to.Ptr("*")}
		if w.existing != nil {
			options = &armdns.RecordSetsClientCreateOrUpdateOptions{IfMatch: w.existing.Etag}
			properties.Metadata = w.existing.Properties.Metadata
		}
		_, err = p.records.CreateOrUpdate(ctx, p.ResourceGroup, zone, name, kind, armdns.RecordSet{Properties: properties}, options)
	}
	if changedMeanwhile(err) {
		changed := sdk.Errorf(sdk.Conflict, "%s %s changed during the call", w.set.GetType(), w.set.GetName())
		changed.Retryable = true
		return changed
	}
	return failed(err, "writing %s %s", w.set.GetType(), w.set.GetName())
}

// relative is a name as Azure takes it in a zone: without the zone, and @ for its apex.
func relative(zone, name string) string {
	if name == zone {
		return "@"
	}
	return strings.TrimSuffix(name, "."+zone)
}

// fromAzure gives a set with no values for an alias to an Azure resource.
func fromAzure(zone string, set *armdns.RecordSet) *adiv1.RecordSet {
	name := zone
	if relative := value(set.Name); relative != "@" {
		name = relative + "." + zone
	}
	converted := &adiv1.RecordSet{Name: name, Type: path.Base(value(set.Type))}
	p := set.Properties
	if p == nil {
		return converted
	}
	converted.Ttl = uint32(min(max(value(p.TTL), 0), math.MaxUint32))
	if p.TargetResource != nil && value(p.TargetResource.ID) != "" {
		return converted
	}
	add := func(format string, args ...any) {
		converted.Values = append(converted.Values, fmt.Sprintf(format, args...))
	}
	for _, r := range p.ARecords {
		add("%s", value(r.IPv4Address))
	}
	for _, r := range p.AaaaRecords {
		add("%s", value(r.IPv6Address))
	}
	for _, r := range p.CaaRecords {
		add(`%d %s "%s"`, value(r.Flags), value(r.Tag), value(r.Value))
	}
	if p.CnameRecord != nil {
		add("%s", value(p.CnameRecord.Cname))
	}
	for _, r := range p.MxRecords {
		add("%d %s", value(r.Preference), value(r.Exchange))
	}
	for _, r := range p.NsRecords {
		add("%s", value(r.Nsdname))
	}
	for _, r := range p.PtrRecords {
		add("%s", value(r.Ptrdname))
	}
	for _, r := range p.SrvRecords {
		add("%d %d %d %s", value(r.Priority), value(r.Weight), value(r.Port), value(r.Target))
	}
	for _, r := range p.TxtRecords {
		var text strings.Builder
		for _, part := range r.Value {
			text.WriteString(value(part))
		}
		add("%s", text.String())
	}
	return converted
}

// toAzure converts a set in the schema's form, which the SDK has checked.
func toAzure(set *adiv1.RecordSet) *armdns.RecordSetProperties {
	p := &armdns.RecordSetProperties{TTL: to.Ptr(int64(set.GetTtl()))}
	for _, v := range set.GetValues() {
		fields := strings.Fields(v)
		switch set.GetType() {
		case "A":
			p.ARecords = append(p.ARecords, &armdns.ARecord{IPv4Address: &v})
		case "AAAA":
			p.AaaaRecords = append(p.AaaaRecords, &armdns.AaaaRecord{IPv6Address: &v})
		case "CAA":
			_, quoted, _ := strings.Cut(v, `"`)
			p.CaaRecords = append(p.CaaRecords, &armdns.CaaRecord{Flags: number(fields[0]), Tag: &fields[1], Value: to.Ptr(strings.TrimSuffix(quoted, `"`))})
		case "CNAME":
			p.CnameRecord = &armdns.CnameRecord{Cname: &v}
		case "MX":
			p.MxRecords = append(p.MxRecords, &armdns.MxRecord{Preference: number(fields[0]), Exchange: &fields[1]})
		case "NS":
			p.NsRecords = append(p.NsRecords, &armdns.NsRecord{Nsdname: &v})
		case "PTR":
			p.PtrRecords = append(p.PtrRecords, &armdns.PtrRecord{Ptrdname: &v})
		case "SRV":
			p.SrvRecords = append(p.SrvRecords, &armdns.SrvRecord{Priority: number(fields[0]), Weight: number(fields[1]), Port: number(fields[2]), Target: &fields[3]})
		case "TXT":
			p.TxtRecords = append(p.TxtRecords, &armdns.TxtRecord{Value: split(v)})
		}
	}
	return p
}

func number(digits string) *int32 {
	n, _ := strconv.ParseInt(digits, 10, 32)
	return to.Ptr(int32(n))
}

// split cuts a text into a TXT record's strings, never inside a character: Azure takes them as JSON strings.
func split(text string) []*string {
	var parts []*string
	for len(text) > maxString {
		end := maxString
		for !utf8.RuneStart(text[end]) {
			end--
		}
		parts, text = append(parts, to.Ptr(text[:end])), text[end:]
	}
	return append(parts, &text)
}
