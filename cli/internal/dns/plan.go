// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/cli/internal/entail"
)

// ttl is the TTL of every set autark8s writes.
const ttl = 300

// Plan is what brings a cluster's DNS at its providers in line with what it wants. newPlan reads the providers; Apply
// makes the changes, in the order Print shows them.
type Plan struct {
	cluster string
	steps   []step
	// cleanups delete, last, the cluster's own marked sets that it no longer wants, by zone.
	cleanups []zoneChanges
	manual   []Record
	notes    []string
}

// step makes one zone, its records, its delegation and its grants.
type step struct {
	zone   Zone
	driver *Driver
	target
	// changes and lines are those of the zone the records go to.
	changes  batch
	lines    []string
	delegate *delegation
	grant    string
}

// target is a zone as the providers hold it.
type target struct {
	// create says the zone is still to make.
	create   bool
	delegate *delegation
	listed   []*adiv1.RecordSet
}

// batch is the changes to one zone: markers are made before the sets they mark, and deleted after them, each in its own
// call, so a set a driver wrote is never left without its marker.
type batch struct {
	markers, sets []*adiv1.Change
}

func (b batch) empty() bool { return len(b.markers) == 0 && len(b.sets) == 0 }

// delegation is the NS set of a zone in its parent; its values are the zone's name servers, known once the zone exists.
type delegation struct {
	parent      string
	driver      *Driver
	owner       string
	listed      []*adiv1.RecordSet
	nameServers []string
	// delegated says the parent already holds the NS set, so the parent is read no more.
	delegated bool
	// planned and lines are the changes newPlan found for a zone that exists.
	planned batch
	lines   []string
}

// diff is the change that sets the zone's NS in the parent to its name servers.
func (d *delegation) diff(zone string, nameServers []string) (batch, []string, error) {
	return diff(d.parent, []owned{{Record{Name: zone, Type: "NS", Values: sorted(nameServers)}, d.owner}}, d.listed)
}

type zoneChanges struct {
	zone    string
	driver  *Driver
	changes batch
	lines   []string
}

// newPlan lists what the providers hold for each zone of w, through drivers, by provider, each logged in.
func newPlan(ctx context.Context, w Wanted, drivers map[string]*Driver) (Plan, error) {
	p := Plan{cluster: w.Cluster, manual: w.Manual}
	lists := &listings{}
	wanted := map[string][]owned{} // the sets the cluster wants in each zone, by zone
	for _, z := range w.Zones {
		s, err := p.newStep(ctx, z, drivers, lists, w.Writers[z.Provider])
		if err != nil {
			return p, err
		}
		for _, r := range s.zone.Records {
			wanted[z.Name] = append(wanted[z.Name], owned{r, clusterOwner(w.Cluster)})
		}
		if s.delegate != nil {
			wanted[s.delegate.parent] = append(wanted[s.delegate.parent], owned{Record{Name: s.zone.Name, Type: "NS"}, s.delegate.owner})
		}
		p.steps = append(p.steps, s)
	}
	for _, zone := range lists.order {
		c := cleanup(zone, w.Cluster, lists.sets[zone], wanted[zone])
		if !c.changes.empty() {
			c.driver = lists.drivers[zone]
			p.cleanups = append(p.cleanups, c)
		}
	}
	return p, nil
}

// owned is a set and its owner, as markerOwner reads it.
type owned struct {
	Record
	owner string
}

// listings holds each zone's sets, read once.
type listings struct {
	sets    map[string][]*adiv1.RecordSet
	drivers map[string]*Driver
	order   []string
}

func (l *listings) list(ctx context.Context, d *Driver, zone string) ([]*adiv1.RecordSet, error) {
	if sets, ok := l.sets[zone]; ok {
		return sets, nil
	}
	sets, err := d.Records(ctx, zone)
	if err != nil {
		return nil, err
	}
	l.add(d, zone, sets)
	return sets, nil
}

func (l *listings) add(d *Driver, zone string, sets []*adiv1.RecordSet) {
	if l.sets == nil {
		l.sets, l.drivers = map[string][]*adiv1.RecordSet{}, map[string]*Driver{}
	}
	l.sets[zone], l.drivers[zone] = sets, d
	l.order = append(l.order, zone)
}

func (p *Plan) newStep(ctx context.Context, z Zone, drivers map[string]*Driver, lists *listings, principal string) (step, error) {
	s := step{zone: z, driver: drivers[z.Provider]}
	var err error
	if s.target, err = p.read(ctx, z, drivers, lists); err != nil {
		return s, err
	}
	s.delegate = s.target.delegate
	var want []owned
	for _, r := range z.Records {
		want = append(want, owned{r, clusterOwner(p.cluster)})
	}
	if s.changes, s.lines, err = diff(z.Name, want, s.listed); err != nil {
		return s, err
	}
	if z.Make && !s.create && find(s.listed, zoneMarkerName(z.Name), "TXT") == nil {
		p.notes = append(p.notes, fmt.Sprintf("the zone %s exists and autark8s didn't make it: it writes its records there, and never deletes the zone", z.Name))
	}
	if s.delegate != nil && !s.create {
		if s.delegate.planned, s.delegate.lines, err = s.delegate.diff(z.Name, s.delegate.nameServers); err != nil {
			return s, err
		}
	} else if s.delegate != nil {
		// A zone still to make has no name servers yet: this checks only that its delegation is sync's to write.
		if _, _, err := s.delegate.diff(z.Name, nil); err != nil {
			return s, err
		}
	}
	p.ownership(&s)
	if principal != "" {
		granted := false
		if !s.create {
			principals, err := s.driver.Grants(ctx, z.Name)
			if err != nil {
				return s, err
			}
			granted = slices.ContainsFunc(principals, func(have string) bool { return strings.EqualFold(have, principal) })
		}
		if !granted {
			s.grant = principal
		}
	}
	return s, nil
}

// ownership carries a cluster's v0.1 records over to the bridge. It writes the v0.2 ownership record for each v0.1
// record the cluster's external-dns owns in the zone, and, until the zone is delegated, imports the parent's records
// under the zone and their twins before the delegation. A delegated zone is the bridge's: the parent is read no more.
func (p *Plan) ownership(s *step) {
	owner := entail.Owner(p.cluster, s.zone.Provider)
	for _, twin := range Twins(s.listed, p.cluster, s.zone.Provider) {
		if wanted(s.zone.Records, twin.Name, twin.Kind) {
			continue
		}
		p.place(s, twin, nil, owner)
	}
	if s.delegate == nil {
		return
	}
	if s.delegate.delegated {
		for _, set := range s.delegate.listed {
			if set.Name == s.zone.Name || !under(set.Name, s.zone.Name) {
				continue
			}
			p.notes = append(p.notes, fmt.Sprintf("the parent %s still holds %s %s, under the delegated %s: it is left behind", s.delegate.parent, set.Name, set.Type, s.zone.Name))
		}
		return
	}
	for _, twin := range Twins(s.delegate.listed, p.cluster, s.zone.Provider) {
		if !under(twin.Name, s.zone.Name) || wanted(s.zone.Records, twin.Name, twin.Kind) {
			continue
		}
		p.place(s, twin, s.delegate.listed, owner)
	}
}

// place writes a twin to the zone, and, when the record lives in from, its copy first. The record and its twin
// reconcile independently, so a twin already written does not hide a record still to copy or change.
func (p *Plan) place(s *step, twin Twin, from []*adiv1.RecordSet, owner string) {
	if from != nil {
		if record := find(from, twin.Name, twin.Kind); record != nil {
			switch have := find(s.listed, twin.Name, twin.Kind); {
			case have == nil:
				s.changes.sets = append(s.changes.sets, &adiv1.Change{Change: &adiv1.Change_Create{Create: &adiv1.RecordSet{Name: record.Name, Type: record.Type, Ttl: record.Ttl, Values: record.Values}}})
				s.lines = append(s.lines, fmt.Sprintf("copy %s %s into %s", twin.Name, twin.Kind, s.zone.Name))
			case !slices.Equal(sorted(have.Values), sorted(record.Values)):
				s.changes.sets = append(s.changes.sets, &adiv1.Change{Change: &adiv1.Change_Update_{Update: &adiv1.Change_Update{From: have, To: &adiv1.RecordSet{Name: record.Name, Type: record.Type, Ttl: record.Ttl, Values: record.Values}}}})
				s.lines = append(s.lines, fmt.Sprintf("change %s %s in %s, from %s", twin.Name, twin.Kind, s.zone.Name, strings.Join(have.Values, ", ")))
			}
		}
	}
	if have := find(s.listed, twin.Set.Name, "TXT"); have != nil {
		if _, held, ok := ownerValue(have.Values); ok && held == owner {
			return
		}
	}
	s.changes.sets = append(s.changes.sets, &adiv1.Change{Change: &adiv1.Change_Create{Create: twin.Set}})
	s.lines = append(s.lines, fmt.Sprintf("write %s TXT in %s", twin.Set.Name, s.zone.Name))
}

// under says name is a record of zone: the zone itself, or below it.
func under(name, zone string) bool { return name == zone || strings.HasSuffix(name, "."+zone) }

// wanted says the zone already wants the record, which diff handles with its own marker.
func wanted(records []Record, name, kind string) bool {
	return slices.ContainsFunc(records, func(r Record) bool { return r.Name == name && r.Type == kind })
}

// read lists the zone and its parent. A zone its driver can't make must already exist and be delegated by its parent.
func (p *Plan) read(ctx context.Context, z Zone, drivers map[string]*Driver, lists *listings) (target, error) {
	t, d := target{}, drivers[z.Provider]
	if z.Make {
		zone, err := d.Zone(ctx, z.Name)
		if err != nil {
			return t, err
		}
		t.delegate = &delegation{parent: z.Parent, driver: drivers[z.ParentProvider], owner: z.DelegationOwner, nameServers: zone.GetNameServers()}
		if t.delegate.listed, err = lists.list(ctx, t.delegate.driver, z.Parent); err != nil {
			return t, err
		}
		if t.create = zone == nil; t.create {
			lists.add(d, z.Name, nil)
			return t, nil
		}
		t.delegate.delegated = find(t.delegate.listed, z.Name, "NS") != nil
		t.listed, err = lists.list(ctx, d, z.Name)
		return t, err
	}
	listed, err := lists.list(ctx, d, z.Name)
	if notFound(err) {
		return t, fmt.Errorf("there is no zone %s at %s: make it, or give it a parent in dns.zones for autark8s to make it", z.Name, z.Provider)
	}
	if err != nil {
		return t, err
	}
	t.listed = listed
	if z.Below == "" {
		return t, nil
	}
	if find(listed, z.Below, "NS") != nil {
		return t, fmt.Errorf("%s delegates %s, which would hide the cluster's records: the driver of %s can't make zones, so they go into %s; remove the delegation, and the zone if the server holds it", z.Name, z.Below, z.Provider, z.Name)
	}
	// A server answers for names under a zone it holds from that zone, delegated or not.
	switch _, err := d.Records(ctx, z.Below); {
	case err == nil:
		return t, fmt.Errorf("the zone %s exists at %s and hides the cluster's records: the driver of %s can't make zones, so they go into %s; delete the zone", z.Below, z.Provider, z.Provider, z.Name)
	case denied(err):
		p.notes = append(p.notes, fmt.Sprintf("%s wouldn't say whether it holds a zone %s, which would hide the cluster's records: make sure it doesn't", z.Provider, z.Below))
	case !notFound(err):
		return t, err
	}
	p.notes = append(p.notes, fmt.Sprintf("the driver of %s can't make zones: the cluster's records go into %s, under %s, and its writer can write all of %s", z.Provider, z.Name, z.Below, z.Name))
	return t, nil
}

// planLines is what the step would do, in order.
func (s step) planLines() []string {
	var lines []string
	if s.create {
		lines = append(lines, fmt.Sprintf("make the zone %s at %s", s.zone.Name, s.zone.Provider))
	}
	lines = append(lines, s.lines...)
	if s.delegate != nil && s.create {
		lines = append(lines, fmt.Sprintf("delegate %s from %s at %s, to the name servers it is made with", s.zone.Name, s.delegate.parent, s.delegate.driver.Provider))
	} else if s.delegate != nil {
		lines = append(lines, s.delegate.lines...)
	}
	if s.grant != "" {
		lines = append(lines, fmt.Sprintf("grant %s the right to write %s", s.grant, s.zone.Name))
	}
	return lines
}

// diff is the changes that give a zone the wanted sets, each with its owner's marker. It refuses to touch a set that has
// no marker of that owner.
func diff(zone string, want []owned, listed []*adiv1.RecordSet) (batch, []string, error) {
	var changes batch
	var lines []string
	for _, w := range want {
		set := &adiv1.RecordSet{Name: w.Name, Type: w.Type, Ttl: ttl, Values: w.Values}
		markerSet, err := marker(w)
		if err != nil {
			return changes, nil, err
		}
		have, haveMarker := find(listed, set.Name, set.Type), find(listed, markerSet.Name, "TXT")
		if haveMarker != nil && markerOwner(haveMarker.Values) != w.owner {
			return changes, nil, fmt.Errorf("%s %s in %s is marked as %s's, not %s's", set.Name, set.Type, zone, ownerName(markerOwner(haveMarker.Values)), ownerName(w.owner))
		}
		if cname := find(listed, set.Name, "CNAME"); cname != nil && set.Type != "CNAME" {
			return changes, nil, fmt.Errorf("%s in %s is a CNAME: autark8s doesn't write over it; delete it, or stop stating what needs it", set.Name, zone)
		}
		switch {
		case have == nil:
			changes.sets = append(changes.sets, &adiv1.Change{Change: &adiv1.Change_Create{Create: set}})
			lines = append(lines, fmt.Sprintf("write %s in %s", w.Record, zone))
		case !slices.Equal(sorted(have.Values), sorted(set.Values)):
			if haveMarker == nil {
				return changes, nil, fmt.Errorf("%s %s in %s exists and has no autark8s marker: it holds %s, and autark8s wants %s; mark it, or delete it, or stop stating what needs it", set.Name, set.Type, zone, strings.Join(have.Values, ", "), strings.Join(set.Values, ", "))
			}
			changes.sets = append(changes.sets, &adiv1.Change{Change: &adiv1.Change_Update_{Update: &adiv1.Change_Update{From: have, To: set}}})
			lines = append(lines, fmt.Sprintf("change %s in %s, from %s", w.Record, zone, strings.Join(have.Values, ", ")))
		case haveMarker == nil:
			// An unmarked set equal to the wanted one is marked as the cluster's, and is the cluster's from then on.
			lines = append(lines, fmt.Sprintf("mark %s in %s as %s's: it exists, unmarked", w.Record, zone, ownerName(w.owner)))
		}
		if haveMarker == nil {
			changes.markers = append(changes.markers, &adiv1.Change{Change: &adiv1.Change_Create{Create: markerSet}})
		}
	}
	return changes, lines, nil
}

// cleanup is the changes that delete the cluster's own marked sets in a zone that it no longer wants, with their markers.
func cleanup(zone, cluster string, listed []*adiv1.RecordSet, want []owned) zoneChanges {
	c := zoneChanges{zone: zone}
	for _, m := range listed {
		name, kind, ok := markedSet(m.Name)
		if !ok || m.Type != "TXT" || markerOwner(m.Values) != clusterOwner(cluster) {
			continue
		}
		if slices.ContainsFunc(want, func(w owned) bool { return w.Name == name && w.Type == kind }) {
			continue
		}
		if have := find(listed, name, kind); have != nil {
			c.changes.sets = append(c.changes.sets, &adiv1.Change{Change: &adiv1.Change_Delete{Delete: have}})
			c.lines = append(c.lines, fmt.Sprintf("delete %s %s %s from %s", name, kind, strings.Join(have.Values, ", "), zone))
		}
		c.changes.markers = append(c.changes.markers, &adiv1.Change{Change: &adiv1.Change_Delete{Delete: m}})
	}
	return c
}

func marker(w owned) (*adiv1.RecordSet, error) {
	name, err := markerName(w.Name, w.Type)
	if err != nil {
		return nil, err
	}
	return &adiv1.RecordSet{Name: name, Type: "TXT", Ttl: ttl, Values: []string{markerValue(w.owner)}}, nil
}

func find(sets []*adiv1.RecordSet, name, kind string) *adiv1.RecordSet {
	for _, s := range sets {
		if s.Name == name && s.Type == kind {
			return s
		}
	}
	return nil
}

func sorted(values []string) []string {
	s := slices.Clone(values)
	slices.Sort(s)
	return s
}

// Empty says the plan changes nothing at the providers.
func (p Plan) Empty() bool {
	for _, s := range p.steps {
		if s.create || !s.changes.empty() || s.grant != "" || s.delegate != nil && !s.delegate.planned.empty() {
			return false
		}
	}
	return len(p.cleanups) == 0
}

// Print writes what the plan would do, and each fallback it takes.
func (p Plan) Print(w io.Writer) {
	for _, n := range p.notes {
		fmt.Fprintf(w, "dns: %s\n", n)
	}
	for _, r := range p.manual {
		fmt.Fprintf(w, "dns: no dns.infra.provider: make %s yourself\n", r)
	}
	for _, s := range p.steps {
		for _, l := range s.planLines() {
			fmt.Fprintf(w, "dns: would %s\n", l)
		}
	}
	for _, c := range p.cleanups {
		for _, l := range c.lines {
			fmt.Fprintf(w, "dns: would %s\n", l)
		}
	}
}

// Apply makes the plan's changes, zone by zone: the zone, its records, its delegation, its grant; then the deletes. It
// names each as it is done.
func (p Plan) Apply(ctx context.Context, w io.Writer) error {
	for _, s := range p.steps {
		var nameServers []string
		if s.delegate != nil {
			nameServers = s.delegate.nameServers
		}
		if s.create {
			made, created, err := s.driver.EnsureZone(ctx, s.zone.Name)
			if err != nil {
				return err
			}
			nameServers = made.GetNameServers()
			if created {
				marker := &adiv1.RecordSet{Name: zoneMarkerName(s.zone.Name), Type: "TXT", Ttl: ttl, Values: []string{heritage}}
				if err := s.driver.Apply(ctx, s.zone.Name, []*adiv1.Change{{Change: &adiv1.Change_Create{Create: marker}}}); err != nil {
					return err
				}
			}
			fmt.Fprintf(w, "dns: made the zone %s at %s\n", s.zone.Name, s.zone.Provider)
		}
		if err := applyChanges(ctx, w, s.driver, s.zone.Name, s.changes, s.lines); err != nil {
			return err
		}
		if s.delegate != nil {
			changes, lines, err := s.delegate.diff(s.zone.Name, nameServers)
			if err != nil {
				return err
			}
			if err := applyChanges(ctx, w, s.delegate.driver, s.delegate.parent, changes, lines); err != nil {
				return err
			}
		}
		if s.grant != "" {
			if err := s.driver.Grant(ctx, s.zone.Name, s.grant); err != nil {
				return err
			}
			fmt.Fprintf(w, "dns: granted %s the right to write %s\n", s.grant, s.zone.Name)
		}
	}
	for _, c := range p.cleanups {
		if err := applyDeletes(ctx, w, c.driver, c.zone, c.changes, c.lines); err != nil {
			return err
		}
	}
	return nil
}

// applyChanges makes the markers in a zone, then the sets they mark, and names what they did.
func applyChanges(ctx context.Context, w io.Writer, d *Driver, zone string, b batch, lines []string) error {
	return applyInOrder(ctx, w, d, zone, lines, b.markers, b.sets)
}

// applyDeletes deletes sets in a zone, then their markers, and names what they did.
func applyDeletes(ctx context.Context, w io.Writer, d *Driver, zone string, b batch, lines []string) error {
	return applyInOrder(ctx, w, d, zone, lines, b.sets, b.markers)
}

func applyInOrder(ctx context.Context, w io.Writer, d *Driver, zone string, lines []string, calls ...[]*adiv1.Change) error {
	for _, changes := range calls {
		if len(changes) == 0 {
			continue
		}
		if err := d.Apply(ctx, zone, changes); err != nil {
			return err
		}
	}
	for _, l := range lines {
		fmt.Fprintf(w, "dns: done: %s\n", l)
	}
	return nil
}
