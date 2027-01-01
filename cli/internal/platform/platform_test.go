// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package platform

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/release/releasetest"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

const (
	sum    = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	commit = "0123456789abcdef0123456789abcdef01234567"
	mirror = "oci://registry.test/autark8s/kubernetes"
	ghcr   = "oci://ghcr.io/o/r/kubernetes"
)

func write(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func lines(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	} else if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

// fixture is a project whose cluster p pins a release, with stubs of flux and cosign that record how they were run; cosign
// accepts the subject ^good$ alone.
type fixture struct {
	root, cache, log string
	github           release.GitHub
	asked            []string
}

// pin is an OCIRepository of tag of artifact, with a verify block for the subjects when there are any.
func pin(artifact, tag string, subjects ...string) string {
	entry := fmt.Sprintf("kind: OCIRepository\nspec:\n  url: %s\n  ref:\n    tag: %s\n    digest: sha256:%s\n", artifact, tag, sum)
	if len(subjects) > 0 {
		entry += "  verify:\n    provider: cosign\n    matchOIDCIdentity:\n"
	}
	for _, s := range subjects {
		entry += fmt.Sprintf("      - issuer: ^https://issuer$\n        subject: %s\n", s)
	}
	return entry
}

// newFixture pins tag of artifact, with a verify block for each subject; compare is what GitHub answers for a branch.
func newFixture(t *testing.T, artifact, tag string, subjects []string, compare map[string]string) *fixture {
	t.Helper()
	f := &fixture{root: t.TempDir(), cache: t.TempDir(), log: t.TempDir()}
	t.Setenv("XDG_CACHE_HOME", f.cache)
	t.Setenv(FolderVar, "")
	f.entry(t, "kind: ConfigMap\n---\n"+pin(artifact, tag, subjects...))
	bin := t.TempDir()
	write(t, filepath.Join(bin, "flux"), "#!/bin/sh\necho \"$*\" >>"+f.log+"/pulls\n[ -z \"$STUB_RACE\" ] || { for last; do :; done; mkdir \"${last%.*}\"; echo other >\"${last%.*}/cluster\"; }\n"+
		"while [ $# -gt 0 ]; do [ \"$1\" = --output ] && echo pulled >\"$2/cluster\"; shift; done\n", 0o755)
	write(t, filepath.Join(bin, "cosign"), "#!/bin/sh\necho \"$*\" >>"+f.log+"/verifies\ncase \"$*\" in *'^good$'*) ;; *) echo no matching signature >&2; exit 1 ;; esac\n", 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.asked = append(f.asked, r.URL.Path)
		branch := strings.TrimPrefix(strings.Split(r.URL.Path, "...")[0], "/repos/o/r/compare/")
		status, ok := compare[branch]
		if !ok {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"status":%q,"merge_base_commit":{"sha":%q}}`, status, commit)
	}))
	t.Cleanup(server.Close)
	f.github = release.GitHub{API: server.URL}
	return f
}

func (f *fixture) entry(t *testing.T, text string) {
	t.Helper()
	write(t, filepath.Join(f.root, "kubernetes", "p", "p.autark8s.yaml"), text, 0o644)
}

// kept are the names in the cache.
func (f *fixture) kept(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(f.cache, "autark8s", "kubernetes"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func (f *fixture) dir(t *testing.T) (string, error) {
	t.Helper()
	return Dir(context.Background(), envOf(t, f.root), f.github, "p")
}

// refused checks that the release was neither pulled nor kept, for a reason that holds want.
func (f *fixture) refused(t *testing.T, want string) {
	t.Helper()
	if _, err := f.dir(t); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want an error with %q, got %v", want, err)
	}
	if pulls := lines(t, f.log+"/pulls"); pulls != nil {
		t.Errorf("pulled %v", pulls)
	}
	if kept := f.kept(t); kept != nil {
		t.Errorf("kept a release it refused: %v", kept)
	}
}

func TestDirVerifiesAndPullsThePinnedReleaseOnce(t *testing.T) {
	f := newFixture(t, mirror, "v1.2.3", []string{"^bad$", "^good$"}, nil)
	for range 2 {
		dir, err := f.dir(t)
		if err != nil || lines(t, dir+"/cluster")[0] != "pulled" {
			t.Fatalf("%q, %v", dir, err)
		}
	}
	want := "verify --certificate-oidc-issuer-regexp ^https://issuer$ --certificate-identity-regexp ^good$ registry.test/autark8s/kubernetes@sha256:" + sum
	if got := lines(t, f.log+"/verifies"); len(got) != 2 || got[1] != want {
		t.Errorf("cosign ran as %v", got)
	}
	if got := lines(t, f.log+"/pulls"); len(got) != 1 {
		t.Errorf("pulled %v", got)
	}
	if kept := f.kept(t); len(kept) != 1 {
		t.Errorf("kept %v, want the release alone", kept)
	}
}

func TestDirKeepsWhatAnotherRunPulledFirst(t *testing.T) {
	f := newFixture(t, mirror, "v1.2.3", nil, nil)
	t.Setenv("STUB_RACE", "1")
	dir, err := f.dir(t)
	if err != nil || lines(t, dir+"/cluster")[0] != "other" {
		t.Fatalf("%q, %v", dir, err)
	}
	if kept := f.kept(t); len(kept) != 1 {
		t.Errorf("kept %v, want the release alone", kept)
	}
}

func TestDirRefusesACachedReleaseThatItsVerifyBlockRefuses(t *testing.T) {
	for name, cached := range map[string]string{
		"verify added":     pin(mirror, "v1.2.3"),
		"identity changed": pin(mirror, "v1.2.3", "^good$"),
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, mirror, "v1.2.3", nil, nil)
			f.entry(t, cached)
			if _, err := f.dir(t); err != nil {
				t.Fatal(err)
			}
			f.entry(t, pin(mirror, "v1.2.3", "^bad$"))
			if _, err := f.dir(t); err == nil || !strings.Contains(err.Error(), "no matching signature") {
				t.Errorf("want cosign's refusal, got %v", err)
			}
		})
	}
}

func TestDirVerifiesACachedReleaseAgainForAnotherSource(t *testing.T) {
	pinned := pin(mirror, "v1.2.3", "^good$")
	for name, c := range map[string]struct{ old, new, want string }{
		"address":  {mirror, "oci://other.test/kubernetes", " other.test/kubernetes@sha256:"},
		"insecure": {"  ref:", "  insecure: true\n  ref:", " --allow-insecure-registry "},
		"issuer":   {"^https://issuer$", "^https://other$", " ^https://other$ "},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, mirror, "v1.2.3", []string{"^good$"}, nil)
			for _, entry := range []string{pinned, strings.Replace(pinned, c.old, c.new, 1)} {
				f.entry(t, entry)
				if _, err := f.dir(t); err != nil {
					t.Fatal(err)
				}
			}
			if got := lines(t, f.log+"/verifies"); len(got) != 2 || !strings.Contains(got[1], c.want) {
				t.Errorf("cosign ran as %v", got)
			}
		})
	}
}

func TestDirAsksForTheCommitOfAnotherTagOfACachedGhcrRelease(t *testing.T) {
	f := newFixture(t, ghcr, "v1.2.3", []string{"^good$"}, map[string]string{"main": "behind"})
	if _, err := f.dir(t); err != nil {
		t.Fatal(err)
	}
	f.entry(t, pin(ghcr, "v1.2.4", "^good$"))
	if _, err := f.dir(t); err != nil {
		t.Fatal(err)
	}
	if got := lines(t, f.log+"/verifies"); len(got) != 2 || !strings.Contains(got[1], "refs/tags/v1.2.4") {
		t.Errorf("cosign ran as %v", got)
	}
}

func TestDirTakesNothingFromAFolderNamedAfterTheDigestAlone(t *testing.T) {
	f := newFixture(t, mirror, "v1.2.3", []string{"^bad$"}, nil)
	write(t, filepath.Join(f.cache, "autark8s", "kubernetes", sum, "cluster"), "old\n", 0o644)
	if _, err := f.dir(t); err == nil || !strings.Contains(err.Error(), "no matching signature") {
		t.Errorf("want cosign's refusal, got %v", err)
	}
	f.entry(t, pin(mirror, "v1.2.3", "^good$"))
	if dir, err := f.dir(t); err != nil || lines(t, dir+"/cluster")[0] != "pulled" {
		t.Errorf("%q, %v", dir, err)
	}
}

func TestDirRefusesAReleaseItCannotVerify(t *testing.T) {
	f := newFixture(t, mirror, "v1.2.3", []string{"^bad$"}, nil)
	f.refused(t, "no matching signature")
	f.entry(t, "kind: OCIRepository\nspec:\n  url: "+mirror+"\n  ref: { digest: \"sha256:"+sum+"\" }\n  verify: { provider: cosign, secretRef: { name: keys } }\n")
	f.refused(t, "not keyless cosign")
	f.entry(t, "kind: OCIRepository\nspec:\n  url: "+mirror+"\n  ref: { tag: v1.2.3 }\n")
	f.refused(t, "kubernetes/p/p.autark8s.yaml pins no release by digest")
}

func TestDirStopsWhenItsContextIsCancelledWhileGitHubStalls(t *testing.T) {
	f := newFixture(t, ghcr, "v1.2.3", []string{"^good$"}, nil)
	ctx, github := releasetest.StalledGitHub(t)
	if _, err := Dir(ctx, envOf(t, f.root), github, "p"); !errors.Is(err, context.Canceled) {
		t.Errorf("want the cancelled context's error, got %v", err)
	}
	if pulls := lines(t, f.log+"/pulls"); pulls != nil {
		t.Errorf("pulled %v", pulls)
	}
}

func TestDirBindsAGhcrReleaseToItsTagsCommit(t *testing.T) {
	for name, compare := range map[string]map[string]string{
		"on main":              {"main": "behind"},
		"at main's tip":        {"main": "identical"},
		"on its line's branch": {"main": "diverged", "release/v1.2": "behind"},
	} {
		f := newFixture(t, ghcr, "v1.2.3", []string{"^good$"}, compare)
		if _, err := f.dir(t); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		want := " --certificate-github-workflow-repository o/r --certificate-github-workflow-ref refs/tags/v1.2.3 --certificate-github-workflow-sha " + commit + " ghcr.io/o/r/kubernetes@sha256:" + sum
		if got := lines(t, f.log+"/verifies"); len(got) != 1 || !strings.HasSuffix(got[0], want) {
			t.Errorf("%s: cosign ran as %v", name, got)
		}
	}
}

func TestDirRefusesAGhcrReleaseOffTheReleaseBranches(t *testing.T) {
	for _, compare := range []map[string]string{{"main": "diverged", "release/v1.2": "ahead"}, {}} {
		f := newFixture(t, ghcr, "v1.2.3", []string{"^good$"}, compare)
		f.refused(t, "is not verified")
		if got := lines(t, f.log+"/verifies"); got != nil {
			t.Errorf("cosign ran as %v", got)
		}
	}
	for _, tag := range []string{"main", "v1", "v1.2.3/../x", "v1.2.3-evil"} {
		f := newFixture(t, ghcr, tag, []string{"^good$"}, map[string]string{"main": "behind"})
		f.refused(t, "is not a release")
		if f.asked != nil {
			t.Errorf("%s: asked GitHub %v", tag, f.asked)
		}
	}
}

func TestComposePutsTheNamedFolderBesideTheProjectsFiles(t *testing.T) {
	f := newFixture(t, mirror, "v1.2.3", nil, nil)
	folder := t.TempDir()
	t.Setenv(FolderVar, folder)
	f.refused(t, "has no cluster/")
	write(t, filepath.Join(folder, "cluster", "kustomization.yaml"), "platform\n", 0o644)
	tree := t.TempDir()
	if err := Compose(context.Background(), envOf(t, f.root), f.github, "p", tree); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"p/p.autark8s.yaml", "autark8s/cluster/kustomization.yaml"} {
		if _, err := os.Stat(filepath.Join(tree, "kubernetes", rel)); err != nil {
			t.Error(err)
		}
	}
}

// envOf is the environment of the project at root.
func envOf(t *testing.T, root string) tool.Env {
	t.Helper()
	env, err := tool.For(root)
	if err != nil {
		t.Fatal(err)
	}
	return env
}
