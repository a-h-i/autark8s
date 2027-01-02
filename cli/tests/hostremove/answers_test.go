// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremove

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/hostremoval"
	"github.com/a-h-i/autark8s/cli/internal/openssh/opensshtest"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// answersForReal is hostremoval.Answers before TestMain replaces it.
var answersForReal = hostremoval.Answers

func TestAHostBehindAJumpHostAnswersToTheOperatorsSSH(t *testing.T) {
	t.Parallel()
	for code, want := range map[string]bool{"0": true, "255": false} {
		bin := t.TempDir()
		tooltest.WriteProgram(t, filepath.Join(bin, "ssh"), "#!/bin/sh\nexit "+code+"\n")
		env := tool.Plain(bin).With("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		if got, err := answersForReal(context.Background(), env, "no address"); err != nil || got != want {
			t.Errorf("ssh that exits %s: %t, %v, want %t", code, got, err, want)
		}
	}
}

func TestHostRemoveRefusesVMsBehindALingeringProxy(t *testing.T) {
	p := newRemovalProject(t)
	previous := hostremoval.Answers
	t.Cleanup(func() { hostremoval.Answers = previous })
	hostremoval.Answers = func(ctx context.Context, env tool.Env, _ string) (bool, error) {
		return answersForReal(ctx, env, "no address")
	}
	opensshtest.Proxy(t, "exit 0")
	_, err := p.changesNothing(t, strings.NewReader(""), append([]string{"--apply"}, everyChoice...)...)
	if err == nil || !strings.Contains(err.Error(), "answers at 203.0.113.11 and has VMs: ci/cp-1, ci/worker-1, obs/worker-1\n") {
		t.Errorf("want refusal for the running VMs, got %v", err)
	}
}
