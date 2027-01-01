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
	"time"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/release/releasetest"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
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
	tooltest.WriteProgram(t, filepath.Join(bin, "flux"), "#!/bin/sh\necho \"$*\" >>"+f.log+"/pulls\n[ -z \"$STUB_RACE\" ] || { for last; do :; done; mkdir \"${last%.*}\"; echo other >\"${last%.*}/cluster\"; }\n"+
		"while [ $# -gt 0 ]; do [ \"$1\" = --output ] && echo pulled >\"$2/cluster\"; shift; done\n")
	tooltest.WriteProgram(t, filepath.Join(bin, "cosign"), "#!/bin/sh\necho \"$*\" >>"+f.log+"/verifies\ncase \"$*\" in *'^good$'*) ;; *) echo no matching signature >&2; exit 12 ;; esac\n")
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
	return Dir(context.Background(), tooltest.Env(t, f.root), f.github, Unreached{}, "p")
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
	want := "verify --timeout 1m0s --certificate-oidc-issuer-regexp ^https://issuer$ --certificate-identity-regexp ^good$ registry.test/autark8s/kubernetes@sha256:" + sum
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

func TestDirTellsAnOutageFromAFaultByTheToolsFinalError(t *testing.T) {
	const refused = `Get "https://registry.test/v2/": dial tcp 127.0.0.1:18999: connect: connection refused`
	// cosign 3.1.7 prints its error twice.
	cosign := func(text string) string { return "Error: " + text + "\nerror during command execution: " + text }
	flux := func(text string) string {
		return "► pulling artifact from registry.test/x@sha256:aaaa\n✗ " + text
	}
	const fallback = `Get "https://registry.test/v2/": http: server gave HTTP response to HTTPS client; `
	for name, c := range map[string]struct {
		cosign, flux string
		silent       bool
	}{
		"cosign: refused":          {cosign: cosign(refused), silent: true},
		"cosign: 503":              {cosign: cosign("GET http://registry.test/v2/: unexpected status code 503 Service Unavailable"), silent: true},
		"cosign: 429":              {cosign: cosign("GET http://registry.test/v2/: unexpected status code 429 Too Many Requests"), silent: true},
		"cosign: too many":         {cosign: cosign("GET http://registry.test/v2/: TOOMANYREQUESTS: slow down"), silent: true},
		"cosign: unavailable":      {cosign: cosign("GET http://registry.test/v2/: UNAVAILABLE: service unavailable"), silent: true},
		"cosign: no network":       {cosign: "WARNING: Could not fetch trusted_root.json\n" + cosign(`setting up clients and keys: getting rekor public keys: tuf: failed to download 13.root.json: Get "https://tuf-repo-cdn.sigstore.dev/13.root.json": dial tcp: lookup tuf-repo-cdn.sigstore.dev: connect: network is unreachable`), silent: true},
		"cosign: 403":              {cosign: cosign("GET http://registry.test/v2/: unexpected status code 403 Forbidden")},
		"cosign: 401":              {cosign: cosign("GET http://registry.test/v2/x/manifests/sha256-aaaa.sig: unexpected status code 401 Unauthorized")},
		"cosign: another identity": {cosign: cosign("no matching attestations: failed to verify certificate identity: no matching CertificateIdentity found")},
		"cosign: a warning of an outage before another error": {cosign: `WARNING: Could not fetch trusted_root.json from the TUF repository: Get "https://tuf-repo-cdn.sigstore.dev/17.root.json": dial tcp: connect: network is unreachable` + "\n" + cosign("no matching attestations")},
		"cosign: the registry's own words":                    {cosign: cosign("GET http://registry.test/v2/: DENIED: " + refused)},
		"cosign: the registry's own lines":                    {cosign: cosign("GET http://registry.test/v2/: unexpected status code 403 Forbidden: no\nError: " + refused)},
		"flux: no network":                                    {flux: flux(`Get "https://ghcr.io/v2/": dial tcp: lookup ghcr.io on 127.0.0.53:53: connect: network is unreachable`), silent: true},
		"flux: 503":                                           {flux: flux(fallback + "GET http://registry.test/v2/: unexpected status code 503 Service Unavailable"), silent: true},
		"flux: 404":                                           {flux: flux(fallback + "GET http://registry.test/v2/: unexpected status code 404 Not Found")},
		"flux: no such manifest":                              {flux: flux("GET https://ghcr.io/v2/x/manifests/sha256:aaaa: MANIFEST_UNKNOWN: manifest unknown")},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, mirror, "v1.2.3", []string{"^good$"}, nil)
			bin := t.TempDir()
			for tool, said := range map[string]string{"cosign": c.cosign, "flux": c.flux} {
				file := filepath.Join(bin, tool+".said")
				write(t, file, said+"\n", 0o644)
				tooltest.WriteProgram(t, filepath.Join(bin, tool), fmt.Sprintf("#!/bin/sh\ncat %s >&2\nexit %d\n", file, min(len(said), 1)))
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			_, err := f.dir(t)
			if err == nil {
				t.Fatal("no error")
			}
			if _, silent := errors.AsType[release.Unreachable](err); silent != c.silent {
				t.Errorf("an outage is %v, want %v: %v", silent, c.silent, err)
			}
		})
	}
}

func TestDirSaysWhetherTheReleaseIsAtFault(t *testing.T) {
	const refused = `Error: Get "https://registry.test/v2/": dial tcp: connect: connection refused`
	for name, c := range map[string]struct {
		cosign, flux, want string
		silent             bool
	}{
		"no signature matches":      {cosign: "echo 'Error: none of them' >&2; exit 12", want: "has no valid signature from the identities of its verify block: cosign: Error: none of them"},
		"cosign gives no answer":    {cosign: "echo '" + refused + "' >&2; exit 1", want: "could not be verified: cosign: " + refused, silent: true},
		"cosign says another thing": {cosign: "echo 'Error: odd' >&2; exit 1", want: "could not be verified: cosign: Error: odd"},
		"flux gives no answer":      {cosign: "exit 0", flux: "echo '" + refused + "' >&2; exit 1", want: "could not be fetched: flux: " + refused, silent: true},
		"flux says another thing":   {cosign: "exit 0", flux: "echo '✗ odd' >&2; exit 1", want: "could not be fetched: flux: ✗ odd"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, mirror, "v1.2.3", []string{"^good$"}, nil)
			bin := t.TempDir()
			tooltest.WriteProgram(t, filepath.Join(bin, "cosign"), "#!/bin/sh\n"+c.cosign+"\n")
			tooltest.WriteProgram(t, filepath.Join(bin, "flux"), "#!/bin/sh\n"+c.flux+"\n")
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			_, err := f.dir(t)
			if err == nil || !strings.HasSuffix(err.Error(), c.want) {
				t.Errorf("error %v, want one that ends in %q", err, c.want)
			}
			if _, silent := errors.AsType[release.Unreachable](err); silent != c.silent {
				t.Errorf("an outage is %v, want %v", silent, c.silent)
			}
		})
	}
}

func TestDirStopsWhenItsContextIsCancelledWhileGitHubStalls(t *testing.T) {
	f := newFixture(t, ghcr, "v1.2.3", []string{"^good$"}, nil)
	ctx, github := releasetest.StalledGitHub(t)
	if _, err := Dir(ctx, tooltest.Env(t, f.root), github, Unreached{}, "p"); !errors.Is(err, context.Canceled) {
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
	if err := Compose(context.Background(), tooltest.Env(t, f.root), f.github, Unreached{}, "p", tree); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"p/p.autark8s.yaml", "autark8s/cluster/kustomization.yaml"} {
		if _, err := os.Stat(filepath.Join(tree, "kubernetes", rel)); err != nil {
			t.Error(err)
		}
	}
}

func TestDirRefusesAnEntryFileItCannotReadWhole(t *testing.T) {
	f := newFixture(t, mirror, "v1.2.3", []string{"^good$"}, nil)
	pinned := fmt.Sprintf("kind: OCIRepository\nspec:\n  url: %s\n  ref: {digest: sha256:%s}\n", mirror, sum)
	for name, text := range map[string]string{
		"a key twice":              "metadata:\n  labels: {a: x,\n    a: y}\n" + pinned,
		"a broken second document": pinned + "---\n[\n",
	} {
		t.Run(name, func(t *testing.T) {
			f.entry(t, text)
			f.refused(t, "p.autark8s.yaml: yaml: cannot read line")
		})
	}
}

func TestACosignThatIgnoresItsTimeoutIsStoppedAsAnOutage(t *testing.T) {
	before := overrun
	overrun = 100 * time.Millisecond
	t.Cleanup(func() { overrun = before })
	tooltest.Stub(t, "cosign", "exec sleep 20")
	began := time.Now()
	err := cosign(t.Context(), tooltest.Env(t, t.TempDir()), 100*time.Millisecond, "verify")
	if _, silent := errors.AsType[release.Unreachable](err); !silent || time.Since(began) > 10*time.Second {
		t.Errorf("after %s: %v, want an outage", time.Since(began), err)
	}
}

func TestOnlyAnOutageIsSharedAndOnlyWithTheSameSource(t *testing.T) {
	const outage = `Get "https://registry.test/v2/": dial tcp: connect: connection refused`
	for name, c := range map[string]struct {
		said, old, new string
		runs           int
	}{
		"the same source":  {said: outage, runs: 1},
		"another address":  {said: outage, old: "registry.test/", new: "other.test/", runs: 2},
		"another tag":      {said: outage, old: "v1.2.3", new: "v1.2.4", runs: 2},
		"another digest":   {said: outage, old: sum, new: strings.Repeat("b", 64), runs: 2},
		"insecure":         {said: outage, old: "  ref:", new: "  insecure: true\n  ref:", runs: 2},
		"another identity": {said: outage, old: "^good$", new: "^other$", runs: 2},
		"no outage":        {said: "no matching signature", runs: 2},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, "oci://registry.test/kubernetes", "v1.2.3", []string{"^good$"}, nil)
			ran := filepath.Join(f.log, "ran")
			tooltest.Stub(t, "cosign", "echo run >>"+ran+"\necho 'Error: "+c.said+"' >&2\nexit 1")
			entry, err := os.ReadFile(filepath.Join(f.root, "kubernetes", "p", "p.autark8s.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			unreached := Unreached{}
			for _, text := range []string{string(entry), strings.Replace(string(entry), c.old, c.new, 1)} {
				f.entry(t, text)
				if _, err := Dir(t.Context(), tooltest.Env(t, f.root), f.github, unreached, "p"); err == nil || !strings.Contains(err.Error(), c.said) {
					t.Errorf("error %v, want what cosign said", err)
				}
			}
			if got := lines(t, ran); len(got) != c.runs {
				t.Errorf("cosign ran %d times, want %d", len(got), c.runs)
			}
		})
	}
}
