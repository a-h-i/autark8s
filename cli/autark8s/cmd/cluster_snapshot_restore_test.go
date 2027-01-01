// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/etcdrestore"
	"github.com/a-h-i/autark8s/cli/internal/etcdsnapshot"
)

func init() {
	shortWaits = func(t *testing.T) {
		t.Helper()
		answer, send, start := etcdrestore.AnswerLimit, etcdrestore.SendLimit, etcdrestore.StartLimit
		etcdrestore.AnswerLimit, etcdrestore.SendLimit, etcdrestore.StartLimit = 2*time.Second, 5*time.Second, 5*time.Second
		t.Cleanup(func() { etcdrestore.AnswerLimit, etcdrestore.SendLimit, etcdrestore.StartLimit = answer, send, start })
	}
}

func TestAnInterruptAfterTheFileWasSentSaysThatTheOutcomeIsUnknown(t *testing.T) {
	builtCLI(t)
	p := newRestoreProject(t)
	p.recovers(t, "hangs")
	_, said := p.interrupted(t, syscall.SIGINT, filepath.Join(p.answers, "hanging"), "restore", "small", p.goodFile(t), "--apply")
	contains(t, said, "interrupted", "The outcome is unknown", "Don't restore again")
}

func TestASendingThatNeverEndsHasAnUnknownOutcome(t *testing.T) {
	p := newRestoreProject(t)
	shortWaits(t)
	p.recovers(t, "hangs")
	said, err := p.restore(t, p.goodFile(t))
	if err == nil {
		t.Errorf("restore succeeded:\n%s", said)
	}
	contains(t, said, "talosctl did not answer in time", "The outcome is unknown", "Don't restore again")
	p.leavesNoCopy(t)
}

func TestAControlPlaneNamedAsGoneThatGoesSilentAtTheQuestionIsNotExcused(t *testing.T) {
	p := newRestoreProject(t)
	in := saysYesAfter(func() { p.plane(t, "small-cp-2", "gone") })
	said, err := p.answered(t.Context(), t, in, "restore", "small", p.goodFile(t), "--gone", "small-cp-2")
	p.refuses(t, said, err, "nothing was restored: small-cp-2 does not answer")
}

func TestRestoreRefusesANodeWhoseTimeIsNotAfterTheOneInTheFilesName(t *testing.T) {
	taken, err := time.Parse("small-2006-01-02T15:04:05Z", scheduled)
	if err != nil {
		t.Fatal(err)
	}
	for name, clock := range map[string]time.Time{"before": time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC), "equal": taken} {
		t.Run(name, func(t *testing.T) {
			p := newRestoreProject(t)
			p.clock(t, clock)
			said, err := p.restore(t, p.goodFile(t))
			p.refuses(t, said, err, "the clock of small-cp-1 is wrong")
		})
	}
}

func TestRestoreRefusesANodeWhoseTimeIsNotAboveTheSnapshotsRevision(t *testing.T) {
	now := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	for name, revision := range map[string]int64{"above": now.UnixMilli() + 1, "equal": now.UnixMilli()} {
		t.Run(name, func(t *testing.T) {
			p := newRestoreProject(t)
			p.clock(t, now)
			file := place(t, scheduled+".snap", p.snapshot(t, 500))
			if err := etcdsnapshot.Raise(t.Context(), file, revision); err != nil {
				t.Fatal(err)
			}
			said, err := p.restore(t, file)
			p.refuses(t, said, err, "the clock of small-cp-1 is wrong")
		})
	}
}

func TestRestoreRefusesBesideAControlPlaneThatCannotSayWhetherItHasAnEtcd(t *testing.T) {
	p := newRestoreProject(t)
	p.plane(t, "small-cp-2", "unclear")
	said, err := p.restore(t, p.goodFile(t), "--gone", "small-cp-2")
	p.refuses(t, said, err, "nothing shows whether small-cp-2 has an etcd")
}
