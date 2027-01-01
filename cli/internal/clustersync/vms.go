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

// VMs applies the root's plan, which is saved in file, with a certificate made just before.
func VMs(root tofu.Root, plan tofu.Plan, file string, out, errOut io.Writer) Strategy {
	return func(facts *timeline) []syncplan.Step {
		if !facts.newest().VMs {
			return nil
		}
		return []syncplan.Step{{
			ID: VMsStep, Needs: []string{KubernetesStep, DNSStep, FilesStep}, Title: "Machines", Lines: plan.Lines(),
			Guard: func(context.Context) error { return refusal(facts.newest()) },
			Run: func(ctx context.Context) error {
				certified, err := root.WithCertificate(ctx)
				if err != nil {
					return err
				}
				return certified.Apply(ctx, file, out, errOut)
			},
		}}
	}
}
