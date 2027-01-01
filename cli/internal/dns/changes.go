// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns

import (
	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
)

// ChangeKind is what one change does at a provider.
type ChangeKind string

const (
	MakeZone ChangeKind = "make a zone"
	// WriteRecord writes a record and its marker, or the marker alone beside a record that is there.
	WriteRecord ChangeKind = "write a record"
	// DelegateZone writes a zone's NS record and its marker into its parent.
	DelegateZone ChangeKind = "delegate a zone"
	// GrantZone gives the cluster's writer the right to write a zone.
	GrantZone ChangeKind = "grant a zone"
	// ChangeAddresses gives the API's record other addresses.
	ChangeAddresses ChangeKind = "change addresses"
	// DeleteRecord deletes a record and its marker, or the marker alone of a record that is gone.
	DeleteRecord ChangeKind = "delete a record"
)

// Change is one change a plan makes at a provider.
type Change struct {
	Kind ChangeKind
	// Zone is the zone that is made, delegated or granted, or that holds the record; Provider holds it, or the parent for a DelegateZone.
	Zone, Provider string
	// Parent is the zone that a DelegateZone writes into.
	Parent string
	// Record is the record as it will be; its values are empty for a DeleteRecord, and for the delegation of a zone still to make.
	Record Record
	// Held are the values the provider holds for the record now.
	Held []string
	// Writer is the principal that a GrantZone is for.
	Writer string
	// App is whether the zone is one of the cluster's app zones, and not the infra zone or the domain's.
	App bool
}

// Changes are the plan's changes, in the order Apply makes them. What a provider holds is as it gave it, not made printable.
func (p Plan) Changes() []Change {
	var all []Change
	for _, s := range p.steps {
		app := len(s.zone.Records) == 0 && s.zone.Name != p.domain
		if s.create {
			all = append(all, Change{Kind: MakeZone, Zone: s.zone.Name, Provider: s.zone.Provider, App: app})
		}
		all = append(all, s.changes.list(s.zone.Name, s.zone.Provider, s.listed)...)
		if d := s.delegate; d != nil {
			delegations := []Change{{Record: Record{Name: s.zone.Name, Type: "NS"}}}
			if !s.create {
				delegations = d.planned.list("", "", d.listed)
			}
			for _, c := range delegations {
				c.Kind, c.Zone, c.Provider, c.Parent, c.App = DelegateZone, s.zone.Name, d.driver.Provider, d.parent, app
				all = append(all, c)
			}
		}
		if s.grant != "" {
			all = append(all, Change{Kind: GrantZone, Zone: s.zone.Name, Provider: s.zone.Provider, Writer: s.grant, App: app})
		}
	}
	for _, c := range p.cleanups {
		all = append(all, c.changes.list(c.zone, c.driver.Provider, nil)...)
	}
	return all
}

// list is a batch's changes in a zone, one for each record; listed is what the zone holds.
func (b batch) list(zone, provider string, listed []*adiv1.RecordSet) []Change {
	var all []Change
	named := map[string]bool{}
	for _, one := range b.sets {
		c := Change{Zone: zone, Provider: provider}
		if set := one.GetCreate(); set != nil {
			c.Kind, c.Record = WriteRecord, Record{set.Name, set.Type, set.Values}
		} else if update := one.GetUpdate(); update != nil {
			c.Kind, c.Record, c.Held = ChangeAddresses, Record{update.To.Name, update.To.Type, update.To.Values}, update.From.Values
		} else if set := one.GetDelete(); set != nil {
			c.Kind, c.Record, c.Held = DeleteRecord, Record{Name: set.Name, Type: set.Type}, set.Values
		}
		named[c.Record.Name+" "+c.Record.Type] = true
		all = append(all, c)
	}
	// A marker whose record is not in the batch is a change by itself.
	for _, one := range b.markers {
		c := Change{Kind: WriteRecord, Zone: zone, Provider: provider}
		marker := one.GetCreate()
		if marker == nil {
			c.Kind, marker = DeleteRecord, one.GetDelete()
		}
		c.Record.Name, c.Record.Type, _ = markedSet(marker.GetName())
		if named[c.Record.Name+" "+c.Record.Type] {
			continue
		}
		if have := find(listed, c.Record.Name, c.Record.Type); have != nil {
			c.Record.Values, c.Held = have.Values, have.Values
		}
		all = append(all, c)
	}
	return all
}
