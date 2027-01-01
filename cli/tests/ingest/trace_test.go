// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ingest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The operator sees the user that a credential file holds, which can be a password in the wrong field; the trace does not have it.
func TestATraceHasNoValueOfADecryptedFile(t *testing.T) {
	t.Parallel()
	const secret = "s3cret-in-the-wrong-field"
	p := newPasswordProject(t, "mon", "ci")
	p.hasCredential(t, "ci", secret, "")
	p.hasReceiver(t, nil)
	file := filepath.Join(t.TempDir(), "sync.trace")
	out, err := p.says(t, noTerminal(), "cluster", "sync", "ci", "--trace", file)
	if err == nil || !strings.Contains(err.Error(), "has the user "+secret+", not ci, and no password: put its password in by hand") {
		t.Fatalf("the error shown does not have the value, so this shows nothing: %v:\n%s", err, out)
	}
	trace, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if text := string(trace); strings.Contains(text, secret) || !strings.Contains(text, "has another user than ci, and no password (what it quotes is left out)") {
		t.Errorf("the trace is\n%s", text)
	}
}
