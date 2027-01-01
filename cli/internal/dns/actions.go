// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns

import (
	"context"
	"fmt"
	"io"
	"slices"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
)

// Action is one change of a plan that can be made by itself, once those it needs are made. A record and its marker are one
// action.
type Action struct {
	Change
	// ID names the action in its plan, and in every later plan that still has it.
	ID string
	// Needs are the IDs of the plan's actions that have to be made before this one: the nearest, past zones that have none.
	Needs []string
	// line says what the action would do.
	line string
	// gone is whether the action deletes a marker whose record is gone.
	gone bool
	// apply makes the change and returns what it did, a line for each part.
	apply func(context.Context) ([]string, error)
}

// Actions are the plan's changes one by one, in the order Apply makes them. One can need a later one, where a zone above the
// cluster's own is delegated after it.
func (p Plan) Actions() []Action {
	actions := slices.Clone(p.actions)
	for i := range actions {
		actions[i].Needs = slices.Clone(actions[i].Needs)
	}
	return actions
}

// Apply makes the change and names it. After an error part of it may be made, such as a marker without its record, and
// the next plan has what is left.
func (a Action) Apply(ctx context.Context, w io.Writer) error {
	done, err := a.apply(ctx)
	if err != nil {
		return err
	}
	for _, line := range done {
		fmt.Fprintf(w, "dns: %s\n", line)
	}
	return nil
}

// madeZone is a zone as the provider made it, for the delegation that waits for it.
type madeZone struct {
	done        bool
	nameServers []string
}

func makeZone(z Zone, d *Driver, app bool, made *madeZone) Action {
	return Action{
		Change: Change{Kind: MakeZone, Zone: z.Name, Provider: z.Provider, App: app},
		ID:     zoneID(MakeZone, z),
		line:   fmt.Sprintf("make the zone %s at %s", z.Name, z.Provider),
		apply: func(ctx context.Context) ([]string, error) {
			zone, created, err := d.EnsureZone(ctx, z.Name)
			if err != nil {
				return nil, err
			}
			if created {
				marker := &adiv1.RecordSet{Name: zoneMarkerName(z.Name), Type: "TXT", Ttl: ttl, Values: []string{heritage}}
				if err := d.Apply(ctx, z.Name, []*adiv1.Change{{Change: &adiv1.Change_Create{Create: marker}}}); err != nil {
					return nil, err
				}
			}
			made.done, made.nameServers = true, zone.GetNameServers()
			return []string{fmt.Sprintf("made the zone %s at %s", z.Name, z.Provider)}, nil
		},
	}
}

// delegateMade delegates a zone that is still to make, to the name servers it is made with.
func delegateMade(z Zone, to *delegation, app bool, made *madeZone) Action {
	return Action{
		Change: Change{Kind: DelegateZone, Zone: z.Name, Provider: to.driver.Provider, Record: Record{Name: z.Name, Type: "NS"}, App: app},
		ID:     zoneID(DelegateZone, z),
		line:   fmt.Sprintf("delegate %s from %s at %s, to the name servers it is made with", z.Name, to.parent, to.driver.Provider),
		apply: func(ctx context.Context) ([]string, error) {
			if !made.done {
				return nil, fmt.Errorf("the zone %s is not made yet, so %s can't delegate it", z.Name, to.parent)
			}
			c, err := to.diff(z.Name, made.nameServers)
			if err != nil || c == nil {
				return nil, err
			}
			return c.apply(ctx, to.driver, to.parent)
		},
	}
}

// delegates is the change as the delegation of a zone that exists.
func (c setChange) delegates(z Zone, from *delegation, app bool) Action {
	a := c.action(from.driver)
	a.Kind, a.Zone, a.App, a.ID = DelegateZone, z.Name, app, zoneID(DelegateZone, z)
	return a
}

func grant(z Zone, d *Driver, app bool, principal string) Action {
	return Action{
		Change: Change{Kind: GrantZone, Zone: z.Name, Provider: z.Provider, Writer: principal, App: app},
		ID:     zoneID(GrantZone, z),
		line:   fmt.Sprintf("grant %s the right to write %s", principal, z.Name),
		apply: func(ctx context.Context) ([]string, error) {
			if err := d.Grant(ctx, z.Name, principal); err != nil {
				return nil, err
			}
			return []string{fmt.Sprintf("granted %s the right to write %s", principal, z.Name)}, nil
		},
	}
}

// action makes the change in its zone.
func (c setChange) action(d *Driver) Action {
	zone := c.Zone
	return Action{
		Change: c.Change,
		ID:     fmt.Sprintf("%s: %s %s in %s at %s", c.Kind, c.Record.Name, c.Record.Type, zone, c.Provider),
		line:   c.line,
		apply:  func(ctx context.Context) ([]string, error) { return c.apply(ctx, d, zone) },
	}
}

func (c setChange) apply(ctx context.Context, d *Driver, zone string) ([]string, error) {
	for _, one := range c.calls {
		if err := d.Apply(ctx, zone, []*adiv1.Change{one}); err != nil {
			return nil, err
		}
	}
	return []string{"done: " + c.line}, nil
}

// zoneID names an action on a zone by the provider that holds the zone: two can hold a zone of one name.
func zoneID(kind ChangeKind, z Zone) string {
	return fmt.Sprintf("%s: %s at %s", kind, z.Name, z.Provider)
}
