// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import "github.com/a-h-i/autark8s/cli/internal/syncplan"

// The IDs of the steps, each one kind of change.
const (
	KubernetesStep = "kubernetes"
	DNSStep        = "dns"
	FilesStep      = "files"
	VMsStep        = "vms"
)

// Strategy gives the steps of one kind of change and what they need, or none where the facts have no such change.
type Strategy func(*timeline) []syncplan.Step

// Sync chains the steps that the strategies give for the facts.
func Sync(f Facts, strategies ...Strategy) (syncplan.Plan, error) {
	facts := &timeline{[]Facts{f}}
	var steps []syncplan.Step
	for _, strategy := range strategies {
		steps = append(steps, strategy(facts)...)
	}
	return syncplan.New(steps)
}
