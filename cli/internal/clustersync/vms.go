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
		Title: "Machines", Lines: plan.Lines(), Messages: volumeCosts(facts.newest().Cluster, plan.DeletedVolumes()),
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

// volumeCosts name the volumes that the plan deletes, those it replaces apart, with what happens to the data on them.
func volumeCosts(cluster string, deleted []tofu.DeletedVolume) []syncplan.Message {
	var said []syncplan.Message
	for _, group := range []struct {
		replaced       bool
		title, warning string
	}{
		{false, "this deletes volumes of " + cluster + ":", "make sure no valuable data is left on these disks before you apply"},
		{true, "this replaces volumes of " + cluster + ":", "the data does not move to the new volume"},
	} {
		var lines []string
		disks := false
		for _, v := range deleted {
			if v.Replaced == group.replaced {
				lines = append(lines, "    "+v.Name)
				disks = disks || !v.ISO
			}
		}
		if disks {
			lines = append(lines, "  "+group.warning)
		}
		if len(lines) > 0 {
			said = append(said, syncplan.Message{Text: group.title, Lines: lines, Warning: disks})
		}
	}
	for _, v := range deleted {
		if v.ControlPlane != "" {
			said = append(said, syncplan.Message{Warning: true, Text: v.ControlPlane + " is a control plane: its etcd member is lost and is not removed for you; this can break quorum"})
		}
	}
	return said
}
