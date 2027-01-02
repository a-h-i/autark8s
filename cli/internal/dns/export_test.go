// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns

import (
	"context"
	"io"
)

// The steps of Read and Plan, for tests that give them a world without a project.
var (
	OpenAll = openAll
	Want    = wantDNS
	NewPlan = newPlan
)

// Apply makes the plan's changes one after the other, and ends at the first that fails. It names each as it is done.
func (p Plan) Apply(ctx context.Context, w io.Writer) error {
	for _, a := range p.actions {
		if err := a.Apply(ctx, w); err != nil {
			return err
		}
	}
	return nil
}

func (p Plan) Changes() []Change {
	var changes []Change
	for _, a := range p.Actions() {
		changes = append(changes, a.Change)
	}
	return changes
}
