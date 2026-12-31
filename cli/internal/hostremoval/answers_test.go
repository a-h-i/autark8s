// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremoval

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// answersForReal is Answers before a test replaces it.
var answersForReal = Answers

func TestAMachineThatAcceptsOrRefusesAConnectionAnswers(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if !accepts(context.Background(), address) {
		t.Error("one that accepts does not answer")
	}
	listener.Close()
	if !accepts(context.Background(), address) {
		t.Error("one that refuses does not answer")
	}
	if accepts(context.Background(), "no address:22") {
		t.Error("nothing answers")
	}
}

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
