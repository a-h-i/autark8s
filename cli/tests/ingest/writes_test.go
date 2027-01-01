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

// linked puts the text in the file of ci, and makes that of the other cluster a link to it.
func (p ingestProject) linked(t *testing.T, ci, other, text string) {
	t.Helper()
	writeFile(t, p.path(ci), text)
	if err := os.RemoveAll(p.path(other)); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p.path(other)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(p.path(ci), p.path(other)); err != nil {
		t.Fatal(err)
	}
}

func TestObservabilityRefusesTwoClustersWhoseFilesAreOneBeforeItsFirstChange(t *testing.T) {
	t.Parallel()
	const ciVars, monVars = "kubernetes/ci/cluster-vars.yaml", "kubernetes/mon/cluster-vars.yaml"
	sending := newSendingProject(t)
	sending.linked(t, ciVars, monVars, "stale\n")

	passwords := newIngestProject(t, []string{"mon", "ci", "prod"})
	passwords.must(t, "secret", "new", "--k8s-secret", "alloy/alloy-ingest", passwords.credential("ci"), "username", "password")
	passwords.linked(t, passwords.credential("ci"), passwords.credential("prod"), passwords.text(t, passwords.credential("ci")))

	for name, c := range map[string]struct {
		p     ingestProject
		args  []string
		files []string
	}{
		"unset, a generated file": {sending, []string{"unset"}, []string{ciVars, monVars}},
		"set, a generated file":   {sending, []string{"set", "--url", ingestOutside}, []string{ciVars, monVars}},
		"set, a credential":       {passwords, []string{"set", "--cluster", "mon"}, []string{passwords.credential("ci"), passwords.credential("prod")}},
	} {
		t.Run(name, func(t *testing.T) {
			c.p.unchanged(t, func() {
				out, err := c.p.says(t, nil, append(append([]string{"observability"}, c.args...), "--apply")...)
				if err == nil || !strings.Contains(err.Error(), "are the same file") || !strings.Contains(err.Error(), c.files[0]) || !strings.Contains(err.Error(), c.files[1]) {
					t.Errorf("got %v, want a refusal that names %v\n%s", err, c.files, out)
				}
			})
		})
	}
}

func TestAWriteTheDiskRefusesNamesWhatWasWritten(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root writes in read-only folders")
	}
	for name, c := range map[string]struct{ args, written []string }{
		"cluster sync":        {[]string{"cluster", "sync", "ci", "--files-only"}, []string{"created kubernetes/ci/lb-pools.yaml"}},
		"observability unset": {[]string{"observability", "unset", "--apply"}, []string{"changed autark8s.yaml", "created kubernetes/ci/lb-pools.yaml"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newSendingProject(t)
			if err := os.Remove(p.path("kubernetes/ci/lb-pools.yaml")); err != nil {
				t.Fatal(err)
			}
			folder := filepath.Join(t.TempDir(), "locked")
			writeFile(t, filepath.Join(folder, "vars.yaml"), "stale\n")
			vars := p.path("kubernetes/ci/cluster-vars.yaml")
			if err := os.Remove(vars); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(folder, "vars.yaml"), vars); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(folder, 0o555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(folder, 0o755) })

			out, err := p.says(t, nil, c.args...)
			if err == nil {
				t.Fatalf("a refused write passed:\n%s", out)
			}
			saysAll(t, out, c.written...)
			if strings.Contains(out, "changed kubernetes/ci/cluster-vars.yaml") {
				t.Errorf("names a file it did not write:\n%s", out)
			}
			if _, err := os.Stat(p.path("kubernetes/ci/lb-pools.yaml")); err != nil {
				t.Error(err)
			}
		})
	}
}

// refusesOneFile runs the command, which must refuse the two files that are one and change nothing.
func (p ingestProject) refusesOneFile(t *testing.T, one, other string, args ...string) {
	t.Helper()
	p.unchanged(t, func() {
		out, err := p.says(t, nil, args...)
		if err == nil || !strings.Contains(err.Error(), "are the same file") || !strings.Contains(err.Error(), one) || !strings.Contains(err.Error(), other) {
			t.Errorf("got %v, want a refusal that names %s and %s\n%s", err, one, other, out)
		}
	})
}

func TestSignalAddRefusesAGeneratedFileThatIsACredentialBeforeItsFirstChange(t *testing.T) {
	t.Parallel()
	const vars = "kubernetes/ci/cluster-vars.yaml"
	p := newPasswordProject(t, "mon", "ci")
	p.hasIngest(t, map[string]any{"cluster": "mon"})
	credential := p.credential("ci")
	p.must(t, "secret", "new", "--k8s-secret", "alloy/alloy-ingest", credential, "username", "password")
	p.linked(t, credential, vars, p.text(t, credential))
	p.refusesOneFile(t, credential, vars, "cluster", "signal", "add", "ci", "traces", "--apply")
}

func TestTheIngestsSyncRefusesAGeneratedFileThatIsTheIngestsListBeforeItsFirstChange(t *testing.T) {
	t.Parallel()
	const vars = "kubernetes/mon/cluster-vars.yaml"
	p := newPasswordProject(t, "mon", "ci")
	p.hasReceiver(t, nil)
	p.hasCredential(t, "ci", "ci", "a-password")
	p.linked(t, ingestList, vars, p.text(t, ingestList))
	p.refusesOneFile(t, ingestList, vars, "cluster", "sync", "mon", "--files-only")
}
