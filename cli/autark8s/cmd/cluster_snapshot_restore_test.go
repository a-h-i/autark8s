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
)

func init() {
	shortWaits = func(t *testing.T) {
		t.Helper()
		answer, start := etcdrestore.AnswerLimit, etcdrestore.StartLimit
		etcdrestore.AnswerLimit, etcdrestore.StartLimit = 2*time.Second, 5*time.Second
		t.Cleanup(func() { etcdrestore.AnswerLimit, etcdrestore.StartLimit = answer, start })
	}
}

func TestAnInterruptAfterTheFileWasSentSaysThatTheOutcomeIsUnknown(t *testing.T) {
	builtCLI(t)
	p := newRestoreProject(t)
	p.recovers(t, "hangs")
	_, said := p.interrupted(t, syscall.SIGINT, filepath.Join(p.answers, "hanging"), "restore", "small", p.goodFile(t), "--apply")
	contains(t, said, "interrupted", "The outcome is unknown", "Don't restore again")
}

func TestRestoreRefusesANodeWhoseTimeIsBeforeTheOneInTheFilesName(t *testing.T) {
	p := newRestoreProject(t)
	p.clock(t, time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC))
	said, err := p.restore(t, p.goodFile(t))
	p.refuses(t, said, err, "the clock of small-cp-1 is wrong")
}
