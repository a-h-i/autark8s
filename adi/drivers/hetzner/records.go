// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

type zone struct {
	ID                 int64
	Name, Mode, Status string
	TTL                uint32
	Labels             map[string]string
	Protection         struct{ Delete bool }
}

type record struct {
	Value   string `json:"value"`
	Comment string `json:"comment,omitempty"`
}

type rrset struct {
	Name       string                 `json:"name"`
	Type       string                 `json:"type"`
	TTL        *uint32                `json:"ttl"`
	Records    []record               `json:"records"`
	Protection struct{ Change *bool } `json:"protection,omitzero"`
	Labels     map[string]string      `json:"labels,omitempty"`
}

type key struct{ name, kind string }

type holding struct {
	set       *adiv1.RecordSet
	records   map[string]record
	protected bool
}

func (a api) lookup(ctx context.Context, name string) (zone, error) {
	var result struct{ Zone zone }
	if !strings.Contains(name, ".") || strings.Contains(name, "/") {
		return zone{}, sdk.Errorf(sdk.NotFound, "no Hetzner zone named %s", name)
	}
	if err := a.call(ctx, "GET", "/"+url.PathEscape(name), nil, &result); err != nil {
		return zone{}, err
	}
	z := result.Zone
	if z.ID <= 0 || z.Name != name || z.TTL == 0 || z.Mode == "" {
		return zone{}, sdk.Errorf(sdk.Unavailable, "incomplete Hetzner zone %s", name)
	}
	if z.Mode != "primary" {
		return zone{}, sdk.Errorf(sdk.Unsupported, "%s needs a primary zone at Hetzner", name)
	}
	if z.Status != "ok" && z.Status != "updating" && z.Status != "error" {
		return zone{}, sdk.Errorf(sdk.Unavailable, "unknown status for %s", name)
	}
	return z, nil
}

func (a api) zone(ctx context.Context, name string) (zone, error) {
	z, err := a.lookup(ctx, name)
	if err != nil {
		return zone{}, err
	}
	if z.Status == "error" {
		return zone{}, sdk.Errorf(sdk.Unavailable, "check publication of %s at Hetzner", name)
	}
	return z, nil
}

// Hetzner matches a literal wildcard only.
func recordPath(name string) string { return strings.ReplaceAll(url.PathEscape(name), "%2A", "*") }

func (z zone) path() string { return fmt.Sprintf("/%d/rrsets", z.ID) }

func (r rrset) read(z zone) (holding, error) {
	if r.Name == "" || r.Type == "" || len(r.Records) == 0 || r.Protection.Change == nil {
		return holding{}, sdk.Errorf(sdk.Unavailable, "incomplete record set in %s", z.Name)
	}
	name := z.Name
	if r.Name != "@" {
		name = r.Name + "." + name
	}
	set := &adiv1.RecordSet{Name: name, Type: r.Type, Ttl: z.TTL}
	if r.TTL != nil {
		set.Ttl = *r.TTL
	}
	h := holding{set: set, protected: *r.Protection.Change, records: map[string]record{}}
	for _, rr := range r.Records {
		value, ok := valueOf(z.Name, r.Type, rr.Value)
		if _, exists := h.records[value]; !ok || rr.Value == "" || exists {
			set.Values = nil
			return h, nil
		}
		h.records[value] = rr
		set.Values = append(set.Values, value)
	}
	slices.Sort(set.Values)
	return h, nil
}

type page struct {
	Sets []rrset `json:"rrsets"`
	Meta struct {
		Pagination struct {
			Page int
			Size int             `json:"per_page"`
			Next json.RawMessage `json:"next_page"`
			Last *int            `json:"last_page"`
		}
	}
}

func (a api) list(ctx context.Context, z zone) (map[key]holding, error) {
	held := map[key]holding{}
	for n := 1; ; n++ {
		var result page
		path := fmt.Sprintf("%s?page=%d&per_page=50", z.path(), n)
		if err := a.call(ctx, "GET", path, nil, &result); err != nil {
			return nil, err
		}
		p := result.Meta.Pagination
		count := len(result.Sets)
		more := string(p.Next) != "null"
		if p.Page != n || p.Size != 50 || count == 0 || count > p.Size ||
			more && (string(p.Next) != strconv.Itoa(n+1) || count != p.Size) ||
			p.Last != nil && (*p.Last < n || (*p.Last > n) != more) {
			return nil, sdk.Errorf(sdk.Unavailable, "inconsistent Hetzner page %d for %s", n, z.Name)
		}
		for _, r := range result.Sets {
			h, err := r.read(z)
			if err != nil {
				return nil, err
			}
			k := key{h.set.Name, h.set.Type}
			if _, exists := held[k]; exists {
				return nil, sdk.Errorf(sdk.Unavailable, "repeated %s %s from Hetzner", k.kind, k.name)
			}
			held[k] = h
		}
		if !more {
			break
		}
	}
	if held[key{z.Name, "SOA"}].set == nil || held[key{z.Name, "NS"}].set == nil {
		return nil, sdk.Errorf(sdk.Unavailable, "missing apex records for %s", z.Name)
	}
	return held, nil
}

func (p *provider) Records(ctx context.Context, name string) ([]*adiv1.RecordSet, error) {
	z, err := p.api.zone(ctx, name)
	if err != nil {
		return nil, err
	}
	held, err := p.api.list(ctx, z)
	if err != nil {
		return nil, err
	}
	sets := make([]*adiv1.RecordSet, 0, len(held))
	for _, h := range held {
		sets = append(sets, h.set)
	}
	return sets, nil
}

const actionBatch = 25

func (p *provider) Apply(ctx context.Context, name string, changes []*adiv1.Change) error {
	ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	z, err := p.api.zone(ctx, name)
	if err != nil {
		return err
	}
	held, err := p.api.list(ctx, z)
	if err != nil {
		return err
	}
	var plan []mutation
	replayed := 0
	for _, change := range changes {
		target := sdk.Target(change)
		h := held[key{target.Name, target.Type}]
		steps, err := h.plan(z, change)
		if err != nil {
			return err
		}
		if len(steps) == 0 {
			replayed++
		}
		plan = append(plan, steps...)
	}
	if z.Status == "updating" {
		return sdk.Errorf(sdk.Unavailable, "Hetzner is publishing %s", name)
	}
	if replayed > 0 {
		var history struct{ Actions []action }
		path := fmt.Sprintf("/%d/actions?sort=id:desc&per_page=%d", z.ID, min(replayed, actionBatch))
		if err := p.api.call(ctx, "GET", path, nil, &history); err != nil {
			return err
		}
		if history.Actions == nil {
			return sdk.Errorf(sdk.Unavailable, "missing Hetzner action history")
		}
		for _, act := range history.Actions {
			if act.Status != "success" {
				return sdk.Errorf(sdk.Unavailable, "Hetzner action %d for %s is %s (%s)", act.ID, name, act.Status, act.Error.Code)
			}
		}
	}
	pending := map[int64]string{}
	for i, m := range plan {
		if i > 0 {
			prev := plan[i-1]
			if len(pending) >= actionBatch || prev.method == "DELETE" && m.method != "DELETE" || strings.HasSuffix(prev.path, "/actions/change_ttl") {
				if err := p.api.wait(ctx, pending); err != nil {
					return err
				}
			}
		}
		if err := p.api.start(ctx, m, pending); err != nil {
			if created, ok := m.body.(rrset); ok && sdk.AsError(err).Code == sdk.Conflict {
				if err = p.api.checkCreate(ctx, z, created, err); err == nil {
					continue
				}
			}
			if sdk.AsError(err).Code == sdk.NotFound {
				return sdk.Errorf(sdk.Unavailable, "Hetzner resource disappeared during change to %s", name)
			}
			return err
		}
	}
	return p.api.wait(ctx, pending)
}

func (a api) checkCreate(ctx context.Context, z zone, want rrset, conflict error) error {
	var result struct{ RRSet rrset }
	path := z.path() + "/" + recordPath(want.Name) + "/" + want.Type
	if err := a.call(ctx, "GET", path, nil, &result); err != nil {
		if sdk.AsError(err).Code == sdk.NotFound {
			return conflict
		}
		return err
	}
	got, err := result.RRSet.read(z)
	if err != nil {
		return err
	}
	if result.RRSet.Name != want.Name || result.RRSet.Type != want.Type || got.set.Ttl != *want.TTL || len(got.set.Values) != len(want.Records) {
		return conflict
	}
	for _, rr := range want.Records {
		value, ok := valueOf(z.Name, want.Type, rr.Value)
		if _, exists := got.records[value]; !ok || !exists {
			return conflict
		}
	}
	return nil
}

func (h holding) plan(z zone, c *adiv1.Change) ([]mutation, error) {
	step, err := sdk.Decide(h.set, c)
	if err != nil || step == (sdk.Step{}) {
		return nil, err
	}
	t := sdk.Target(c)
	if h.protected {
		return nil, sdk.Errorf(sdk.Conflict, "lift change protection at Hetzner for %s %s", t.Type, t.Name)
	}
	switch t.Type {
	case "A", "AAAA", "CAA", "CNAME", "MX", "NS", "PTR", "SRV", "TXT":
	default:
		return nil, sdk.Errorf(sdk.Unsupported, "the driver cannot write %s", t.Type)
	}
	name := strings.TrimSuffix(t.Name, "."+z.Name)
	if t.Name == z.Name {
		name = "@"
	}
	path := z.path() + "/" + recordPath(name) + "/" + t.Type
	if step.Delete {
		return []mutation{{"DELETE", path, nil}}, nil
	}
	want := step.Put
	if want.Ttl < 60 || want.Ttl > 2147483647 {
		return nil, sdk.Errorf(sdk.InvalidArgument, "Hetzner TTL for %s must be between 60 and 2147483647 seconds", t.Name)
	}
	var records []record
	for _, value := range want.Values {
		rr, ok := h.records[value]
		if !ok {
			rr.Value = wire(t.Type, value)
		}
		records = append(records, rr)
	}
	if h.set == nil {
		return []mutation{{"POST", z.path(), rrset{Name: name, Type: t.Type, TTL: &want.Ttl, Records: records}}}, nil
	}
	var steps []mutation
	if want.Ttl != h.set.Ttl {
		steps = append(steps, mutation{"POST", path + "/actions/change_ttl", map[string]uint32{"ttl": want.Ttl}})
	}
	if !slices.Equal(h.set.Values, want.Values) {
		steps = append(steps, mutation{"POST", path + "/actions/set_records", map[string][]record{"records": records}})
	}
	return steps, nil
}
