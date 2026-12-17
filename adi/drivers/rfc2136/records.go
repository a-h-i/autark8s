// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package rfc2136

import (
	"context"
	"fmt"
	"strings"

	"github.com/miekg/dns"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

// setKey names a set in a zone: its name fully qualified, in lower case, with the trailing dot.
type setKey struct {
	name string
	kind uint16
}

type contents map[setKey][]dns.RR

// set is the set under a key in the schema's form, or nil when there is none.
func (c contents) set(k setKey) *adiv1.RecordSet {
	if len(c[k]) == 0 {
		return nil
	}
	return fromDNS(k, c[k])
}

func (p *provider) Records(ctx context.Context, zone string) ([]*adiv1.RecordSet, error) {
	held, err := p.transfer(ctx, zone)
	if err != nil {
		return nil, err
	}
	sets := make([]*adiv1.RecordSet, 0, len(held))
	for k := range held {
		if !signers[k.kind] {
			sets = append(sets, held.set(k))
		}
	}
	return sets, nil
}

// transfer reads a whole zone.
func (p *provider) transfer(ctx context.Context, zone string) (contents, error) {
	held, records := contents{}, 0
	doing := "reading the zone " + zone
	err := p.exchange(ctx, doing, new(dns.Msg).SetAxfr(dns.Fqdn(zone)), func(answer *dns.Msg) (bool, error) {
		ended := false
		for _, rr := range answer.Answer {
			header := rr.Header()
			soa := header.Rrtype == dns.TypeSOA
			// A transfer starts and ends with the zone's SOA record.
			if ended || (records == 0 && !soa) {
				return false, sdk.Errorf(sdk.Internal, "%s: %s did not answer with a zone transfer", doing, p.address)
			}
			ended = soa && records > 0
			records++
			if !soa {
				k := setKey{dns.CanonicalName(header.Name), header.Rrtype}
				held[k] = append(held[k], rr)
			}
		}
		if records == 0 {
			return false, sdk.Errorf(sdk.Internal, "%s: %s answered with no records", doing, p.address)
		}
		return ended, nil
	})
	return held, err
}

// write is what a change takes at the server.
type write struct {
	setKey
	step     sdk.Step
	existing []dns.RR
	wanted   []dns.RR
}

// Apply works out and checks every change on one transfer of the zone, and sends them in one update when they fit, so a
// conflict then changes nothing. A server may answer success for a record it ignores, so Apply reads the zone again.
func (p *provider) Apply(ctx context.Context, zone string, changes []*adiv1.Change) error {
	held, err := p.transfer(ctx, zone)
	if err != nil {
		return err
	}
	var writes []write
	for _, change := range changes {
		w, err := plan(held, change)
		if err != nil {
			return err
		}
		if w.step != (sdk.Step{}) {
			writes = append(writes, w)
		}
	}
	if len(writes) == 0 {
		return nil
	}
	if err := p.send(ctx, zone, writes); err != nil {
		return err
	}
	if held, err = p.transfer(ctx, zone); err != nil {
		return err
	}
	for _, w := range writes {
		if err := w.check(held); err != nil {
			return err
		}
	}
	return nil
}

func (p *provider) send(ctx context.Context, zone string, writes []write) error {
	messages, err := updates(zone, writes)
	if err != nil {
		return err
	}
	for i, message := range messages {
		err := p.exchange(ctx, "updating the zone "+zone, message, func(*dns.Msg) (bool, error) { return true, nil })
		if failure := sdk.AsError(err); failure != nil {
			if i > 0 {
				failure.Message += fmt.Sprintf("; before that, the server made %d of the batch's %d updates", i, len(messages))
			}
			return failure
		}
	}
	return nil
}

func plan(held contents, change *adiv1.Change) (write, error) {
	target := sdk.Target(change)
	kind, err := typeOf(target.GetType())
	if err != nil {
		return write{}, err
	}
	if change, err = normal(change); err != nil {
		return write{}, err
	}
	w := write{setKey: setKey{dns.Fqdn(target.GetName()), kind}}
	w.existing = held[w.setKey]
	if w.step, err = sdk.Decide(held.set(w.setKey), change); err != nil || w.step.Put == nil {
		return w, err
	}
	w.wanted, err = toDNS(w.step.Put)
	return w, err
}

// check fails when the zone does not hold what was written.
func (w write) check(held contents) error {
	now := held.set(w.setKey)
	if w.step.Delete && now == nil {
		return nil
	}
	if w.step.Put != nil {
		left, err := sdk.Decide(now, &adiv1.Change{Change: &adiv1.Change_Create{Create: w.step.Put}})
		if err == nil && left == (sdk.Step{}) {
			return nil
		}
	}
	holds := "nothing"
	if now != nil {
		holds = fmt.Sprintf("%q with TTL %d", now.GetValues(), now.GetTtl())
	}
	return sdk.Errorf(sdk.Conflict, "%s %s: the server answered success, but holds %s: it ignores what the zone can't hold, such as a CNAME beside another set, or someone else changed the set",
		dns.Type(w.kind), strings.TrimSuffix(w.name, "."), holds)
}

// maxUpdate is the longest update, in bytes, that leaves room for its signature in a DNS message.
const maxUpdate = dns.MaxMsgSize - 1024

// updates puts the writes, in their order, in as few messages as they fit in.
func updates(zone string, writes []write) ([]*dns.Msg, error) {
	var messages []*dns.Msg
	message := new(dns.Msg).SetUpdate(dns.Fqdn(zone))
	for _, w := range writes {
		expected, changed := message.Answer, message.Ns
		w.addTo(message)
		if message.Len() > maxUpdate && len(expected) > 0 {
			message.Answer, message.Ns = expected, changed
			messages = append(messages, message)
			message = new(dns.Msg).SetUpdate(dns.Fqdn(zone))
			w.addTo(message)
		}
		if message.Len() > maxUpdate {
			return nil, sdk.Errorf(sdk.InvalidArgument, "%s %s doesn't fit in a DNS message", dns.Type(w.kind), strings.TrimSuffix(w.name, "."))
		}
	}
	return append(messages, message), nil
}

// addTo adds the write to an update, on the condition that the set is still as it was read.
func (w write) addTo(update *dns.Msg) {
	set := []dns.RR{&dns.ANY{Hdr: dns.RR_Header{Name: w.name, Rrtype: w.kind}}}
	if len(w.existing) == 0 {
		update.RRsetNotUsed(set)
	} else {
		update.Used(w.existing)
		update.RemoveRRset(set)
	}
	update.Insert(w.wanted)
}
