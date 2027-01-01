// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// A tofu that plans a change and leaves no log stands for one whose log has another form.
func TestAQuietPlanWhoseLogCannotBeReadIsShownInFull(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tofu"), []byte("#!/bin/sh\necho 'the whole plan, with its warnings'\necho 'and its errors' >&2\nexit 2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	changes, err := Root{env: tool.Plain(dir).With("PATH", dir+":"+os.Getenv("PATH"))}.PlanQuietly(t.Context(), filepath.Join(dir, "plan"), &out, &errOut)
	if err != nil || !changes || out.String() != "the whole plan, with its warnings\n" || errOut.String() != "and its errors\n" {
		t.Errorf("changes %v, error %v\nstdout: %q\nstderr: %q", changes, err, out.String(), errOut.String())
	}
}

func TestAQuietPlanShowsTheWarningsAndOnlyAFailureInFull(t *testing.T) {
	const check = "resource \"terraform_data\" \"a\" {\n  input = \"x\"\n}\n\ncheck \"c\" {\n  assert {\n    condition     = terraform_data.a.input == \"y\"\n    error_message = \"the check says so\"\n  }\n}\n"
	for name, tc := range map[string]struct {
		config, out, errOut string
		changes, fails      bool
	}{
		"a warning":  {config: check, errOut: "OpenTofu warns: Check block assertion failed\n  on main.tf line 7\n  the check says so\n", changes: true},
		"no changes": {config: "locals {\n  a = 1\n}\n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			r := Root{env: tool.Plain(dir)}
			if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(tc.config), 0o600); err != nil {
				t.Fatal(err)
			}
			if out, err := r.Command(t.Context(), "init", "-input=false", "-no-color").CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			var out, errOut bytes.Buffer
			changes, err := r.PlanQuietly(t.Context(), filepath.Join(t.TempDir(), "plan"), &out, &errOut)
			if err != nil || changes != tc.changes || out.String() != tc.out || errOut.String() != tc.errOut {
				t.Errorf("changes %v, error %v\nstdout: %q\nstderr: %q", changes, err, out.String(), errOut.String())
			}
		})
	}
}
