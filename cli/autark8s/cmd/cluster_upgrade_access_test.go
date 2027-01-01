// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// privateFolder matches the folder for decrypted files of one run of cluster small.
func privateFolder() string {
	return filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "autark8s", "*", "*", "small", ".private.*")
}

func privateFolders(t *testing.T) []string {
	t.Helper()
	found, err := filepath.Glob(privateFolder())
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// noting makes the talosctl of which note the talosconfig it was given before it does what it did.
func (p upgradeProject) noting(t *testing.T, which string) {
	t.Helper()
	script, err := os.ReadFile(filepath.Join(p.answers, which))
	if err != nil {
		t.Fatal(err)
	}
	p.script(t, which, `grep -q 'key:' "$talosconfig" && echo "$talosconfig" >`+filepath.Join(p.answers, "talosconfig")+"\n"+string(script))
}

func TestNoUpgradeLeavesItsAdminCertificateBehind(t *testing.T) {
	plain := func(t *testing.T, _ upgradeProject) context.Context { return t.Context() }
	// interrupted is a run that is interrupted in the talosctl of which.
	interrupted := func(which string) func(*testing.T, upgradeProject) context.Context {
		return func(t *testing.T, p upgradeProject) context.Context {
			ready := filepath.Join(p.answers, "ready")
			p.script(t, which, ": >"+ready+"\nexec sleep 60\n")
			return interruptOnce(t, ready)
		}
	}
	replayed := func(which, run string) func(*testing.T, upgradeProject) context.Context {
		return func(t *testing.T, p upgradeProject) context.Context {
			p.replay(t, which, run)
			return t.Context()
		}
	}
	for name, c := range map[string]struct {
		make    func(*testing.T, upgradeProject) context.Context
		args    []string
		wantErr string
	}{
		"a dry run":              {plain, nil, ""},
		"a dry run that fails":   {replayed("dry", "skipped-minor"), nil, talosFailed + "; no version changed"},
		"an interrupted dry run": {interrupted("dry"), nil, "the dry run of small was cut off: context canceled; no version changed"},
		"an upgrade":             {plain, []string{"--apply"}, ""},
		"an upgrade that fails":  {replayed("upgrade", "interrupted-at-a-kubelet"), []string{"--apply"}, talosFailed},
		"an interrupted upgrade": {interrupted("upgrade"), []string{"--apply"}, "the upgrade of small was cut off: context canceled"},
		"a kubelet left behind": {func(t *testing.T, p upgradeProject) context.Context {
			p.nodes(t, behind(t, testdata(t, "kubectl-get-nodes.json"), "small-worker-1"))
			return t.Context()
		}, []string{"--apply"}, behindError},
	} {
		t.Run(name, func(t *testing.T) {
			p := newUpgradeProject(t)
			ctx := c.make(t, p)
			p.noting(t, "dry")
			p.noting(t, "upgrade")
			out, err := p.upgradeContext(ctx, noTerminal(), c.args...)
			if c.wantErr == "" && err != nil || c.wantErr != "" && (err == nil || err.Error() != c.wantErr) {
				t.Errorf("got %v:\n%s", err, out)
			}
			raw, err := os.ReadFile(filepath.Join(p.answers, "talosconfig"))
			if err != nil {
				t.Fatal("talosctl was given no talosconfig with a key")
			}
			folder := filepath.Dir(strings.TrimSpace(string(raw)))
			if matched, err := filepath.Match(privateFolder(), folder); err != nil || !matched {
				t.Errorf("the talosconfig was in %s", folder)
			}
			if left := privateFolders(t); left != nil {
				t.Errorf("left behind: %q", left)
			}
		})
	}

	t.Run("a certificate that can't be made", func(t *testing.T) {
		p := newUpgradeProject(t)
		stubTool(t, "sops", "#!/bin/sh\nls -d \"$XDG_RUNTIME_DIR\"/autark8s/*/*/small/.private.* >"+p.answers+"/folders\nexit 1\n")
		if _, err := p.upgrade(t, noTerminal(), "--apply"); err == nil {
			t.Error("the command did not fail")
		}
		if raw, err := os.ReadFile(filepath.Join(p.answers, "folders")); err != nil || len(raw) == 0 {
			t.Errorf("there was no folder when sops ran: %v", err)
		}
		if left := privateFolders(t); left != nil {
			t.Errorf("left behind: %q", left)
		}
	})
}
