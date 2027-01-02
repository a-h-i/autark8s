// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package effects

import (
	"fmt"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/entail"
)

// Snapshots is what to say of a cluster's scheduled etcd snapshots when the plan changes them. filesOnly is a run that leaves the
// control planes as they are.
func Snapshots(cluster string, s entail.Snapshots, filesOnly bool) []string {
	fullSync := fmt.Sprintf("  the job's access to the Talos API is not changed: only `autark8s cluster sync %s`, without --files-only, does that", cluster)
	switch {
	case s.Action == entail.Create:
		lines := []string{
			fmt.Sprintf("this adds a job to %s that takes an etcd snapshot on the schedule %q, in UTC, to the bucket %s", cluster, s.Stated.Schedule, s.Stated.S3.Bucket),
			"  a snapshot opens with the age keys of " + SnapshotKeys(s),
		}
		if filesOnly {
			lines = append(lines, fullSync+", and the job can't run before it")
		}
		return lines
	case s.Action == entail.Remove:
		stay := "  the snapshots in the bucket and the credential file stay"
		if filesOnly {
			return []string{fmt.Sprintf("this removes the job that takes etcd snapshots of %s", cluster), stay, fullSync}
		}
		return []string{fmt.Sprintf("this removes the job that takes etcd snapshots of %s, and its access to the Talos API", cluster), stay}
	case s.Rekeyed:
		return []string{fmt.Sprintf("new etcd snapshots of %s open with the age keys of %s; those already taken open with the keys they were taken for", cluster, SnapshotKeys(s))}
	}
	return nil
}

// SnapshotKeys says whose age keys open a snapshot.
func SnapshotKeys(s entail.Snapshots) string {
	if len(s.Keys.Admins) == 0 {
		return "etcd.backups.recipients"
	}
	noun := "admin"
	if len(s.Keys.Admins) > 1 {
		noun = "admins"
	}
	return "the " + noun + " " + strings.Join(s.Keys.Admins, ", ")
}
