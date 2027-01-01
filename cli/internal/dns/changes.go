// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns

// ChangeKind is what one change does at a provider.
type ChangeKind string

const (
	MakeZone ChangeKind = "make a zone"
	// WriteRecord writes the API's record and its marker, or the marker alone beside a record that is there.
	WriteRecord ChangeKind = "write a record"
	// DelegateZone writes a zone's NS record and its marker into its parent.
	DelegateZone ChangeKind = "delegate a zone"
	// GrantZone gives the cluster's writer the right to write a zone.
	GrantZone ChangeKind = "grant a zone"
	// ChangeAddresses gives the API's record other addresses.
	ChangeAddresses ChangeKind = "change addresses"
	// DeleteRecord deletes a record and its marker, or the marker alone of a record that is gone or HeldWithoutValues.
	DeleteRecord ChangeKind = "delete a record"
)

// Change is one change a plan makes at a provider.
type Change struct {
	Kind ChangeKind
	// Zone is the zone that is made, delegated or granted, or that holds the record; Provider holds it, or the parent for a DelegateZone.
	Zone, Provider string
	// Record is the record as it will be; its values are empty for a DeleteRecord, and for the delegation of a zone still to make.
	Record Record
	// Held are the values the provider holds for the record now.
	Held []string
	// HeldWithoutValues is whether the record of a DeleteRecord is there and holds no plain values: an alias or the like.
	HeldWithoutValues bool
	// Writer is the principal that a GrantZone is for.
	Writer string
	// App is whether the zone is one of the cluster's app zones, and not the infra zone or the domain's.
	App bool
}

// Changes are the plan's changes, in the order of its actions, but in each zone the markers whose record is gone come last.
// What a provider holds is as it gave it, not made printable.
func (p Plan) Changes() []Change {
	var all, gone []Change
	for i, a := range p.actions {
		if a.gone {
			gone = append(gone, a.Change)
		} else {
			all = append(all, a.Change)
		}
		if next := i + 1; next == len(p.actions) || p.actions[next].Zone != a.Zone || p.actions[next].Provider != a.Provider {
			all, gone = append(all, gone...), nil
		}
	}
	return all
}
