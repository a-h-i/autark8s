// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremove

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/hostremoval"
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
