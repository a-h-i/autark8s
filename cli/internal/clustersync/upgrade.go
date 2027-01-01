// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"context"
	"fmt"

	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

// Upgrade is the plan of cluster upgrade: Kubernetes, whether an upgrade is due or not.
func Upgrade(k Kubernetes) (syncplan.Plan, error) {
	name, version := k.cluster.Name, k.run.Version
	k.Kept = "no version changed"
	k.Again = fmt.Sprintf("run `autark8s cluster upgrade %s` again", name)
	return syncplan.New([]syncplan.Step{{
		ID: KubernetesStep,
		Preview: func(ctx context.Context) error {
			_, err := k.Preview(ctx)
			return err
		},
		Run: k.Run,
		Verify: func(ctx context.Context) error {
			if k.LeftBehind(ctx) {
				return fmt.Errorf("%s is not on Kubernetes %s on every node: %s", name, version, k.Again)
			}
			return nil
		},
	}})
}
