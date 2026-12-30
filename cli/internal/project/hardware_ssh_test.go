// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

func TestReadingHardwareTurnsConnectionSharingOff(t *testing.T) {
	bin := t.TempDir()
	log := filepath.Join(bin, "args")
	tooltest.WriteProgram(t, filepath.Join(bin, "ssh"), "#!/bin/sh\necho \"$*\" >"+log+"\nexit 1\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, _, _ = ReadHardware(context.Background(), "192.0.2.7", io.Discard)
	args, _ := os.ReadFile(log)
	if !strings.HasPrefix(string(args), "-o ControlMaster=no -o ControlPath=none root@192.0.2.7 ") {
		t.Errorf("arguments %q", args)
	}
}
