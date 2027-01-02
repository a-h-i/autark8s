// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// said is a message that is wanted: how it starts, and how each line below it does.
type said struct {
	warning bool
	starts  string
	lines   []string
}

// wantSaid fails unless the part says these messages, in this order, all to one stream.
func wantSaid(t *testing.T, part syncplan.Part, stderr bool, want ...said) syncplan.Plan {
	t.Helper()
	plan, err := syncplan.New(part)
	if err != nil {
		t.Fatal(err)
	}
	got := plan.Messages()
	if len(got) != len(want) {
		t.Errorf("%d messages, want %d:\n%+v", len(got), len(want), got)
	}
	for i := range min(len(got), len(want)) {
		m, w := got[i], want[i]
		if !strings.HasPrefix(m.Text, w.starts) || !slices.EqualFunc(m.Lines, w.lines, strings.HasPrefix) || m.Warning != w.warning || m.Stderr != stderr {
			t.Errorf("message %d is %+v, want %+v", i+1, m, w)
		}
	}
	return plan
}

func TestWhatTheFilesLeaveToTheOperator(t *testing.T) {
	waiting := entail.Plan{
		Unwritten: []string{"main"}, WaitingACMEIssuers: []string{"letsencrypt"},
		Stack:     entail.Stack{Cluster: "ci", Others: []entail.OtherStack{{Cluster: "old", File: "apps.yaml"}}, SignIn: "grafana.yaml"},
		Alloy:     entail.Alloy{Removed: true, NoSignals: true},
		Resent:    entail.Resent{Address: "https://ingest.example.com", Files: []string{"alloy.sops.yaml"}},
		Passwords: entail.Passwords{Made: []string{"ci"}, NoReceiver: true, Ingest: "ops"},
		Tenants:   entail.Tenants{Leaving: []string{"old"}},
	}
	wantSaid(t, FileNotes("ci", waiting, []string{"main", "apps"}), false,
		said{true, "dns: no external-dns for main: ", nil},
		said{true, "dns: no DNS-01 solver for letsencrypt: ", nil},
		said{false, "info: dns.writers.apps is unset; ", nil},
		said{true, "lgtm: ci does not run LGTM yet.", []string{"lgtm:   old still lists an LGTM", "lgtm:   grafana.yaml has the starter's sign-in provider"}},
		said{true, "this removes Alloy from ci: ", nil},
		said{true, "alloy: ci runs no Alloy: it states no signals.", nil},
		said{true, "the ingest's address is new, ", nil},
		said{true, "alloy: the ingest learns the password of ci once ", nil},
		said{true, "tenants: old leaves the ingest: ", nil})

	listed := entail.Plan{Stack: entail.Stack{Cluster: "ci", Listed: true}, Tenants: entail.Tenants{Nowhere: []string{"ci"}}}
	wantSaid(t, FileNotes("ci", listed, nil), false,
		said{false, "lgtm: this adds LGTM to ci: ", nil},
		said{true, "lgtm: the alerts of ci are sent nowhere yet.", nil})

	wantSaid(t, FileNotes("ci", entail.Plan{SelfSignsIngest: true}, nil), false,
		said{true, "selfsigned becomes the default issuer of ci, which receives the telemetry: ", nil})

	sealed := entail.Plan{Passwords: entail.Passwords{NoList: true, Unopened: []string{"users.sops.yaml"}}}
	wantSaid(t, FileNotes("ci", sealed, nil), false, said{true, "alloy: not compared with the ingest's list, ", nil})

	if plan := wantSaid(t, FileNotes("ci", entail.Plan{}, nil), false); plan.Len() != 0 {
		t.Error("files that leave nothing to the operator make a change")
	}
}

func TestWhatBecomesOfTheSnapshots(t *testing.T) {
	stated := &topology.EtcdBackups{Schedule: "0 3 * * *"}
	wantSaid(t, SnapshotNotes("ci", entail.Snapshots{Action: entail.Create, Stated: stated}), false,
		said{false, "this adds a job to ci ", []string{"  a snapshot opens with the age keys of "}})
	wantSaid(t, SnapshotNotes("ci", entail.Snapshots{Action: entail.Remove}), false,
		said{true, "this removes the job that takes etcd snapshots of ci, and its access to the Talos API", []string{"  the snapshots in the bucket "}})
	wantSaid(t, SnapshotNotes("ci", entail.Snapshots{Rekeyed: true}), false, said{false, "new etcd snapshots of ci open with ", nil})
}

func TestAChangedLockFileIsToBeCommitted(t *testing.T) {
	wantSaid(t, LockNotes("tofu/ci/.terraform.lock.hcl"), false, said{true, "changed tofu/ci/.terraform.lock.hcl: commit it", nil})
}

func TestNodesThatWereNotCheckedAreNamedOnStandardError(t *testing.T) {
	facts := Facts{Cluster: "ci", File: "v1.37.4", Nodes: []Running{controlPlane("cp", "v1.37.4")}, Silent: []Silent{{Name: "w", Address: "10.0.0.2"}}}
	wantSaid(t, VersionNotes(facts), true, said{true, "could not read the Kubernetes version of w (10.0.0.2): not checked.", nil})
}

func TestWhatASyncCanCostIsSaidWithItsSteps(t *testing.T) {
	shorter := entail.Retention{Shorter: []entail.Shorter{{Tenant: "ci", Signal: "logs", From: 48 * time.Hour, To: 24 * time.Hour}}, Stacks: []string{"ops"}}
	retention := []said{{true, "retention: logs of ci: from 2 days to 1 day", nil}, {true, "retention: data older than that is deleted for good", nil}}
	write := func(context.Context) error { return nil }
	changes := Changes{
		Files:      entail.Plan{Retention: shorter, RemovesTopoLVM: true, TrustRoots: entail.Remove},
		WriteFiles: write,
		Volumes:    Volumes{Held: []string{"pvc-1 on w"}},
	}
	all := append(slices.Clone(retention),
		said{true, "this removes TopoLVM from ci: ", []string{"  remove your own patches ", "  ci holds TopoLVM volumes:", "    pvc-1 on w", "  make sure no valuable data is left "}},
		said{true, "this removes trust-manager and its bundle from ci, ", []string{"  the ConfigMap and the Secret "}})
	wantSaid(t, Sync(everyChange("v1.37.4"), changes), false, all...)

	changes.Files = entail.Plan{RemovesTopoLVM: true, TrustRoots: entail.Create}
	changes.Volumes = Volumes{Err: errors.New("no answer\nfrom the API")}
	wantSaid(t, Sync(everyChange("v1.37.4"), changes), false,
		said{true, "this removes TopoLVM from ci: ", []string{"  remove your own patches ", "  could not list ci's TopoLVM volumes: no answer", "from the API", "  make sure no valuable data is left "}},
		said{false, "this adds trust-manager to ci, ", nil})

	same := Facts{Cluster: "ci", File: "v1.37.4", Nodes: []Running{controlPlane("cp", "v1.37.4")}}
	if plan := wantSaid(t, Sync(same, Changes{Files: entail.Plan{Retention: shorter}}), false, retention...); plan.Len() != 0 {
		t.Errorf("a warning without a change makes %d changes", plan.Len())
	}
}

func TestEveryVolumeThatGoesIsNamed(t *testing.T) {
	deleted := []tofu.DeletedVolume{
		{Name: "the system disk of cp on a", ControlPlane: "cp"}, {Name: "the config image of cp on a", ISO: true},
		{Name: "the config image of w on a", ISO: true, Replaced: true},
	}
	part := notes(VMsStep, volumeCosts("ci", deleted))
	wantSaid(t, part, false,
		said{true, "this deletes volumes of ci:", []string{"    the system disk of cp on a", "    the config image of cp on a", "  make sure no valuable data is left on these disks"}},
		said{false, "this replaces volumes of ci:", []string{"    the config image of w on a"}},
		said{true, "cp is a control plane: its etcd member is lost ", nil})
	deleted[2].ISO = false
	wantSaid(t, notes(VMsStep, volumeCosts("ci", deleted[2:])), false,
		said{true, "this replaces volumes of ci:", []string{"    the config image of w on a", "  the data does not move to the new volume"}})
}
