// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// Scenario 1, as far as it shows without a cluster: what the topology states reaches the job.
func TestTheScheduleAndTheStoreReachTheSnapshotJob(t *testing.T) {
	p := newBackupProject(t)
	p.makeCredential(t)
	p.state(t, strings.NewReplacer("17 2 * * *", "41 */6 * * 1-5", "small-etcd-snapshots", "other-bucket", "https://s3.region-1.example.com", "https://store.example.net:9000", "region: region-1", "region: region-2").Replace(backupSection))
	p.syncs(t)
	runs := p.clusterRuns(t)
	job := the(t, runs, "batch", "CronJob")
	if got := text(job, "spec", "schedule"); got != "41 */6 * * 1-5" {
		t.Errorf("the job runs on %q", got)
	}
	if got := text(job, "spec", "timeZone"); got != "Etc/UTC" {
		t.Errorf("the job's time zone is %q", got)
	}

	settings := the(t, runs, "", "ConfigMap")
	got := map[string]any{}
	for _, container := range list(podOf(job), "containers") {
		for _, from := range list(container, "envFrom") {
			if text(from, "configMapRef", "name") == text(settings, "metadata", "name") {
				data, _ := field(settings, "data").(map[string]any)
				maps.Copy(got, data)
			}
		}
		for _, entry := range list(container, "env") {
			name := text(entry, "name")
			got[name] = field(entry, "value")
			if ref := field(entry, "valueFrom", "secretKeyRef"); ref != nil {
				got[name] = text(ref, "name") + "/" + text(ref, "key")
			}
		}
	}
	for name, want := range map[string]string{
		"CLUSTER_NAME":          "small",
		"S3_PREFIX":             "etcd",
		"BUCKET":                "other-bucket",
		"CUSTOM_S3_ENDPOINT":    "https://store.example.net:9000",
		"AWS_REGION":            "region-2",
		"ENABLE_COMPRESSION":    "true",
		"AWS_ACCESS_KEY_ID":     "etcd-backup-s3/access-key-id",
		"AWS_SECRET_ACCESS_KEY": "etcd-backup-s3/secret-access-key",
	} {
		if got[name] != want {
			t.Errorf("%s is %v, want %s", name, got[name], want)
		}
	}
	credential := the(t, runs, "", "Secret")
	if text(credential, "metadata", "name") != "etcd-backup-s3" {
		t.Errorf("the credential is the Secret %s", text(credential, "metadata", "name"))
	}
}

// A run that hangs would hold up every later one, and the alert must come from a job that failed, not from one still running.
func TestTheSnapshotJobEndsBeforeItsAlertIsDue(t *testing.T) {
	job := the(t, scheduledProject(t).clusterRuns(t), "batch", "CronJob")
	const alertAfter = 2 * 60 * 60
	if deadline, _ := field(job, "spec", "jobTemplate", "spec", "activeDeadlineSeconds").(int); deadline <= 0 || deadline >= alertAfter {
		t.Errorf("the job's deadline is %d seconds, want one below the alert's %d", deadline, alertAfter)
	}
}

func TestAPostQuantumAdminsKeyOpensAScheduledSnapshot(t *testing.T) {
	p := newBackupProject(t)
	quinn := postQuantumRecipient(t)
	p.must(t, "admin", "add", "quinn", "--age", quinn)
	p.makeCredential(t)
	p.must(t, "admin", "remove", "test-admin")
	p.state(t, backupSection)
	p.syncs(t)
	if got := p.opensWith(t); !slices.Equal(got, []string{quinn}) {
		t.Errorf("a snapshot opens with %v, want %s", got, quinn)
	}
}

func TestSyncSaysWhoseKeysOpenTheSnapshotsAndWhatStaysWithoutThem(t *testing.T) {
	p := newBackupProject(t)
	p.makeCredential(t)
	without := p.read(t, backupTopology)
	p.state(t, backupSection)
	names(t, p.syncs(t), `takes an etcd snapshot on the schedule "17 2 \* \* \*", in UTC, to the bucket small-etcd-snapshots`, "age keys of the admin test-admin",
		"access to the Talos API is not changed: only `autark8s cluster sync small`, without --files-only, does that, and the job can't run before it")
	p.must(t, "admin", "add", "ada", "--age", testAgeRecipient(t))
	names(t, p.syncs(t), "new etcd snapshots of small open with the age keys of the admins ada, test-admin")
	writeFile(t, p.path(backupTopology), without)
	names(t, p.syncs(t), "removes the job that takes etcd snapshots of small\n", "the snapshots in the bucket and the credential file stay", "access to the Talos API is not changed")
}
