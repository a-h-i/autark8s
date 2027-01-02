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
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/cli/internal/printable"
)

// ttl is the TTL of every set autark8s writes.
const ttl = 300

// Plan is what brings a cluster's DNS at its providers in line with what it wants. newPlan reads the providers; Apply
// makes the changes, in the order Print shows them, and Actions gives them one by one.
type Plan struct {
	// actions are zone by zone, then the deletes.
	actions []Action
	manual  []Record
	// heldBy is the file that already makes the manual records, when the operator has no records to make.
	heldBy string
	notes  []Note
}

// Note is what the plan leaves to the operator, or a fallback it takes.
type Note struct {
	Text string
	// Warning says that the operator has something to do or to check.
	Warning bool
}

// planner finds the actions of a plan.
type planner struct {
	Plan
	cluster string
	// domain is the name of the zone sync makes for the domain, or "".
	domain  string
	drivers map[string]*Driver
	lists   listings
	// wanted are the sets the cluster wants in each zone.
	wanted map[place][]owned
	// makes and delegates are the IDs of the actions that make and delegate a zone, by its name: each is at one provider.
	makes, delegates map[string]string
	// own is the zone that holds the cluster's own records, and writes are the IDs of the actions that write them.
	own    string
	writes []string
}

// target is a zone as the providers hold it.
type target struct {
	// create says the zone is still to make.
	create   bool
	delegate *delegation
	listed   []*adiv1.RecordSet
}

// delegation is the NS set of a zone in its parent; its values are the zone's name servers, known once the zone exists.
type delegation struct {
	parent      string
	driver      *Driver
	owner       string
	listed      []*adiv1.RecordSet
	nameServers []string
}

// diff is the change that sets the zone's NS in the parent to its name servers, or nil.
func (d *delegation) diff(zone string, nameServers []string) (*setChange, error) {
	return diff(d.parent, d.driver.Provider, owned{Record{Name: zone, Type: "NS", Values: sorted(nameServers)}, d.owner}, d.listed)
}

// setChange is a change of one set and its marker, or of one of the two.
type setChange struct {
	Change
	line string
	// calls are made one after the other: a marker is made before its set and deleted after it, so a set a driver wrote
	// is never left without its marker.
	calls []*adiv1.Change
}

// newPlan lists what the providers hold for each zone of w, through drivers, by provider, each logged in.
func newPlan(ctx context.Context, w Wanted, drivers map[string]*Driver) (Plan, error) {
	p := planner{Plan: Plan{manual: w.Manual}, cluster: w.Cluster, drivers: drivers, wanted: map[place][]owned{}, makes: map[string]string{}, delegates: map[string]string{}}
	if w.Domain != nil {
		p.domain = w.Domain.Name
	}
	for _, z := range w.inOrder() {
		if err := p.addZone(ctx, z, w.writer(z)); err != nil {
			return p.Plan, err
		}
	}
	p.needAbove()
	for _, at := range p.lists.order {
		p.addDeletes(at)
	}
	return p.Plan, nil
}

// needAbove has each zone wait for those above it: it is made after them, and its name resolves once they are delegated.
func (p *planner) needAbove() {
	for i := range p.actions {
		a := &p.actions[i]
		_, above, _ := strings.Cut(a.Zone, ".")
		if a.Kind == MakeZone || a.Kind == DelegateZone {
			a.Needs = append(a.Needs, nearest(above, p.makes)...)
		}
		if a.Kind == DelegateZone {
			a.Needs = append(a.Needs, nearest(above, p.delegates)...)
		}
	}
}

// nearest is the ID of the first zone that has one, of name and the zones above it, or nothing.
func nearest(name string, ids map[string]string) []string {
	for name != "" {
		if id := ids[name]; id != "" {
			return []string{id}
		}
		_, name, _ = strings.Cut(name, ".")
	}
	return nil
}

// owned is a set and its owner, as markerOwner reads it.
type owned struct {
	Record
	owner string
}

// place is a zone at a provider: two providers can each hold a zone of one name.
type place struct{ provider, zone string }

// listings holds each zone's sets, read once.
type listings struct {
	sets  map[place][]*adiv1.RecordSet
	order []place
}

func (l *listings) list(ctx context.Context, d *Driver, zone string) ([]*adiv1.RecordSet, error) {
	if sets, ok := l.sets[place{d.Provider, zone}]; ok {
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
		l.sets = map[place][]*adiv1.RecordSet{}
	}
	at := place{d.Provider, zone}
	l.sets[at] = sets
	l.order = append(l.order, at)
}

// addZone adds what makes one zone, its records, its delegation and its grant to principal.
func (p *planner) addZone(ctx context.Context, z Zone, principal string) error {
	driver, at := p.drivers[z.Provider], place{z.Provider, z.Name}
	t, err := p.read(ctx, z)
	if err != nil {
		return err
	}
	var records []setChange
	for _, r := range z.Records {
		w := owned{r, clusterOwner(p.cluster)}
		p.wanted[at] = append(p.wanted[at], w)
		c, err := diff(z.Name, z.Provider, w, t.listed)
		if err != nil {
			return err
		}
		if c != nil {
			records = append(records, *c)
		}
	}
	if z.Make && !t.create && find(t.listed, zoneMarkerName(z.Name), "TXT") == nil {
		p.note(false, "the zone %s exists and autark8s didn't make it: it writes its records there, and never deletes the zone", z.Name)
	}
	var delegated *setChange
	if t.delegate != nil {
		in := place{t.delegate.driver.Provider, t.delegate.parent}
		p.wanted[in] = append(p.wanted[in], owned{Record{Name: z.Name, Type: "NS"}, t.delegate.owner})
		// A zone still to make has no name servers yet: this checks only that its delegation is sync's to write.
		if delegated, err = t.delegate.diff(z.Name, t.delegate.nameServers); err != nil {
			return err
		}
	}
	granted := principal == ""
	if !granted && !t.create {
		principals, err := driver.Grants(ctx, z.Name)
		if err != nil {
			return err
		}
		granted = slices.ContainsFunc(principals, func(have string) bool { return strings.EqualFold(have, principal) })
	}

	app := len(z.Records) == 0 && z.Name != p.domain
	made := &madeZone{}
	var zone []string
	if t.create {
		p.makes[z.Name] = p.add(makeZone(z, driver, app, made))
		zone = []string{p.makes[z.Name]}
	}
	written := slices.Clone(zone)
	for _, c := range records {
		id := p.add(c.action(driver), zone...)
		written = append(written, id)
		p.writes = append(p.writes, id)
	}
	if len(z.Records) > 0 {
		p.own = z.Name
	}
	if t.create || delegated != nil {
		var a Action
		if t.create {
			a = delegateMade(z, t.delegate, app, made)
		} else {
			a = delegated.delegates(z, t.delegate, app)
		}
		p.delegates[z.Name] = p.add(a, written...)
	}
	if !granted {
		p.add(grant(z, driver, app, principal), zone...)
	}
	return nil
}

// add adds the action with its needs, and returns its ID.
func (p *planner) add(a Action, needs ...string) string {
	a.Needs = slices.Clone(needs)
	p.actions = append(p.actions, a)
	return a.ID
}

func (p *planner) note(warning bool, format string, args ...any) {
	p.notes = append(p.notes, Note{fmt.Sprintf(format, args...), warning})
}

// read lists the zone and its parent. A zone its driver can't make must already exist and be delegated by its parent.
func (p *planner) read(ctx context.Context, z Zone) (target, error) {
	t, d, lists := target{}, p.drivers[z.Provider], &p.lists
	if z.Make {
		zone, err := d.Zone(ctx, z.Name)
		if err != nil {
			return t, err
		}
		t.delegate = &delegation{parent: z.Parent, driver: p.drivers[z.ParentProvider], owner: z.DelegationOwner, nameServers: zone.GetNameServers()}
		t.delegate.listed, err = lists.list(ctx, t.delegate.driver, z.Parent)
		if notFound(err) && z.DelegationOwner == clusterOwner(p.cluster) && canStateParent(z.Parent) {
			// The parent of the cluster's own zone is the zone of the domain, which sync makes with dns.infra.parent.
			return t, fmt.Errorf("there is no zone %s at %s: make it there and delegate it from its parent, or set dns.infra.parent to a zone of dns.zones above it for sync to make it, then run sync again", z.Parent, z.ParentProvider)
		}
		if notFound(err) {
			return t, missingZone(z.Parent, z.ParentProvider)
		}
		if err != nil {
			return t, err
		}
		if t.create = zone == nil; t.create {
			lists.add(d, z.Name, nil)
			return t, nil
		}
		t.listed, err = lists.list(ctx, d, z.Name)
		return t, err
	}
	listed, err := lists.list(ctx, d, z.Name)
	if notFound(err) && (z.Below != "" || !d.Has(sdk.Zones) || !canStateParent(z.Name) || z.Name == p.domain) {
		return t, missingZone(z.Name, z.Provider)
	}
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
		p.note(true, "%s wouldn't say whether it holds a zone %s, which would hide the cluster's records: make sure it doesn't", z.Provider, z.Below)
	case !notFound(err):
		return t, err
	}
	p.note(false, "the driver of %s can't make zones: the cluster's records go into %s, under %s, and its writer can write all of %s", z.Provider, z.Name, z.Below, z.Name)
	return t, nil
}

// missingZone refuses a zone that sync needs and doesn't make.
func missingZone(zone, provider string) error {
	return fmt.Errorf("there is no zone %s at %s: make it there and delegate it from its parent, then run sync again", zone, provider)
}

// canStateParent says dns.zones can give the zone a parent: one of two labels or more, and a delegation there that can be marked.
func canStateParent(zone string) bool {
	_, err := markerName(zone, "NS")
	return err == nil && strings.Count(zone, ".") >= 2
}

// diff is the change that gives a zone the wanted set with its owner's marker, or nil. It refuses to touch a set that has no
// marker of that owner.
func diff(zone, provider string, w owned, listed []*adiv1.RecordSet) (*setChange, error) {
	set := &adiv1.RecordSet{Name: w.Name, Type: w.Type, Ttl: ttl, Values: w.Values}
	markerSet, err := marker(w)
	if err != nil {
		return nil, err
	}
	have, haveMarker := find(listed, set.Name, set.Type), find(listed, markerSet.Name, "TXT")
	if haveMarker != nil && markerOwner(haveMarker.Values) != w.owner {
		return nil, fmt.Errorf("%s %s in %s is marked as %s's, not %s's", set.Name, set.Type, zone, printable.Text(ownerName(markerOwner(haveMarker.Values))), ownerName(w.owner))
	}
	if cname := find(listed, set.Name, "CNAME"); cname != nil && set.Type != "CNAME" {
		return nil, fmt.Errorf("%s in %s is a CNAME: autark8s doesn't write over it; delete it, or stop stating what needs it", set.Name, zone)
	}
	c := setChange{Change: Change{Kind: WriteRecord, Zone: zone, Provider: provider, Record: w.Record}}
	if haveMarker == nil {
		c.calls = append(c.calls, &adiv1.Change{Change: &adiv1.Change_Create{Create: markerSet}})
	}
	switch {
	case have == nil:
		c.calls = append(c.calls, &adiv1.Change{Change: &adiv1.Change_Create{Create: set}})
		c.line = fmt.Sprintf("write %s in %s", w.Record, zone)
	case !slices.Equal(sorted(have.Values), sorted(set.Values)):
		if haveMarker == nil {
			return nil, fmt.Errorf("%s %s in %s exists and has no autark8s marker: it holds %s, and autark8s wants %s; mark it, or delete it, or stop stating what needs it", set.Name, set.Type, zone, held(have), strings.Join(set.Values, ", "))
		}
		c.Kind, c.Held = ChangeAddresses, have.Values
		c.calls = append(c.calls, &adiv1.Change{Change: &adiv1.Change_Update_{Update: &adiv1.Change_Update{From: have, To: set}}})
		c.line = fmt.Sprintf("change %s in %s, from %s", w.Record, zone, held(have))
	case haveMarker == nil:
		// An unmarked set equal to the wanted one is marked as the cluster's, and is the cluster's from then on.
		c.Record.Values, c.Held = have.Values, have.Values
		c.line = fmt.Sprintf("mark %s in %s as %s's: it exists, unmarked", w.Record, zone, ownerName(w.owner))
	default:
		return nil, nil
	}
	return &c, nil
}

// addDeletes deletes the cluster's own marked sets in a zone that it no longer wants, with their markers. A set without
// values stays, since no driver can delete it. Only the cluster's own records can replace a set, so each delete waits until
// they are written and their zone is delegated.
func (p *planner) addDeletes(at place) {
	replaced := slices.Concat(p.writes, nearest(p.own, p.delegates))
	listed := p.lists.sets[at]
	for _, m := range listed {
		name, kind, ok := markedSet(m.Name)
		if !ok || m.Type != "TXT" || markerOwner(m.Values) != clusterOwner(p.cluster) {
			continue
		}
		if slices.ContainsFunc(p.wanted[at], func(w owned) bool { return w.Name == name && w.Type == kind }) {
			continue
		}
		c := setChange{Change: Change{Kind: DeleteRecord, Zone: at.zone, Provider: at.provider, Record: Record{Name: name, Type: kind}}}
		have := find(listed, name, kind)
		switch {
		case have == nil:
			c.line = fmt.Sprintf("delete the marker of %s %s, which is gone, from %s at %s", printable.Text(name), printable.Text(kind), at.zone, at.provider)
		case len(have.Values) == 0:
			c.HeldWithoutValues = true
			c.line = fmt.Sprintf("delete the marker of %s %s at %s. The record stays: it is an alias or the like, so delete it there if nothing uses it", printable.Text(name), printable.Text(kind), at.provider)
		default:
			c.Held = have.Values
			c.calls = append(c.calls, &adiv1.Change{Change: &adiv1.Change_Delete{Delete: have}})
			c.line = fmt.Sprintf("delete %s %s %s from %s at %s", printable.Text(name), printable.Text(kind), held(have), at.zone, at.provider)
		}
		c.calls = append(c.calls, &adiv1.Change{Change: &adiv1.Change_Delete{Delete: m}})
		a := c.action(p.drivers[at.provider])
		a.gone = have == nil
		p.add(a, replaced...)
	}
}

func marker(w owned) (*adiv1.RecordSet, error) {
	name, err := markerName(w.Name, w.Type)
	if err != nil {
		return nil, err
	}
	return &adiv1.RecordSet{Name: name, Type: "TXT", Ttl: ttl, Values: []string{markerValue(w.owner)}}, nil
}

// held is the values a provider holds for a set, as a terminal can show them.
func held(set *adiv1.RecordSet) string { return printable.Text(strings.Join(set.Values, ", ")) }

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

// HeldBy says the file makes the records the project gives no provider for, so Print leaves them to it.
func (p Plan) HeldBy(file string) Plan {
	p.heldBy = file
	return p
}

// Empty says the plan changes nothing at the providers.
func (p Plan) Empty() bool { return len(p.actions) == 0 }

// Notes are what the plan leaves to the operator and the fallbacks it takes, whether or not it changes anything.
func (p Plan) Notes() []Note {
	notes := slices.Clone(p.notes)
	for _, r := range p.manual {
		if p.heldBy != "" {
			notes = append(notes, Note{Text: fmt.Sprintf("no dns.infra.provider: %s makes %s", p.heldBy, r)})
		} else {
			notes = append(notes, Note{Text: fmt.Sprintf("no dns.infra.provider: make %s yourself", r), Warning: true})
		}
	}
	return notes
}

// Print writes what the plan would do, after its notes.
func (p Plan) Print(w io.Writer) {
	for _, n := range p.Notes() {
		fmt.Fprintf(w, "dns: %s\n", n.Text)
	}
	p.PrintChanges(w)
}

// PrintChanges writes what the plan would do.
func (p Plan) PrintChanges(w io.Writer) {
	for _, a := range p.actions {
		fmt.Fprintf(w, "dns: would %s\n", a.line)
	}
}

// Apply makes the plan's changes one after the other, and ends at the first that fails. It names each as it is done.
func (p Plan) Apply(ctx context.Context, w io.Writer) error {
	for _, a := range p.actions {
		if err := a.Apply(ctx, w); err != nil {
			return err
		}
	}
	return nil
}
