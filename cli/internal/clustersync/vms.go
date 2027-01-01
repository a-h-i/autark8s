// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"context"
	"io"

	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
)

// vmChanges applies the root's plan, which is saved in file, with a certificate made just before.
func vmChanges(facts *timeline, root tofu.Root, plan tofu.Plan, file string, out, errOut io.Writer) syncplan.Part {
	part := syncplan.Part{Name: VMsStep}
	if !facts.newest().VMs {
		return part
	}
	part.Steps = []syncplan.Step{{
		Title: "Machines", Lines: plan.Lines(),
		Guard: func(context.Context) error { return refusal(facts.newest()) },
		Run: func(ctx context.Context) error {
			certified, err := root.WithCertificate(ctx)
			if err != nil {
				return err
			}
			return certified.Apply(ctx, file, out, errOut)
		},
	}}
	return part
}
