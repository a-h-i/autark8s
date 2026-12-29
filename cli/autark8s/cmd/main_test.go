// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

func TestMain(m *testing.M) {
	dnstest.Serve()
	code := tooltest.Run(m)
	os.RemoveAll(cliFolder)
	os.Exit(code)
}

// cliFolder holds only the CLI builtCLI built; it is empty until a test asks for it.
var cliFolder string

// builtCLI is the path of the CLI built from this source: linking it takes seconds, so all tests share one build.
func builtCLI(t *testing.T) string {
	t.Helper()
	if cliFolder == "" {
		dir, err := os.MkdirTemp("", "autark8s-cmd.")
		if err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("go", "build", "-buildvcs=false", "-o", filepath.Join(dir, "autark8s"), "..").CombinedOutput(); err != nil {
			os.RemoveAll(dir)
			t.Fatalf("build the CLI: %v\n%s", err, out)
		}
		cliFolder = dir
	}
	return filepath.Join(cliFolder, "autark8s")
}
