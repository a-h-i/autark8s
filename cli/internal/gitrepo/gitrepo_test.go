// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package gitrepo

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/release/releasetest"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

func parse(t *testing.T, text string) URL {
	t.Helper()
	u, err := ParseURL(text)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// newKey is an SSH key made from n alone.
func newKey(t *testing.T, n byte) Key {
	t.Helper()
	seed := make([]byte, ed25519.SeedSize)
	seed[0] = n
	k, err := ssh.NewPublicKey(ed25519.NewKeyFromSeed(seed).Public())
	if err != nil {
		t.Fatal(err)
	}
	return Key{k}
}

func TestAURLGivesItsHostAndItsHTTPSForm(t *testing.T) {
	for text, want := range map[string][2]string{
		"ssh://git@github.com/o/p":              {"github.com", "https://github.com/o/p.git"},
		"ssh://git@github.com/o/p.git":          {"github.com", "https://github.com/o/p.git"},
		"ssh://git@git.example.com:22/o/p":      {"git.example.com", "https://git.example.com/o/p.git"},
		"ssh://git@git.example.com:2222/a/b/~p": {"[git.example.com]:2222", "https://git.example.com/a/b/~p.git"},
		"https://git.example.com:8443/o/p":      {"[git.example.com]:8443", "https://git.example.com:8443/o/p"},
	} {
		u := parse(t, text)
		if got := [2]string{u.KnownHostsName(), u.HTTPS()}; got != want || u.String() != text {
			t.Errorf("%s: %v", text, got)
		}
	}
}

func TestAURLFluxCannotUseIsRefused(t *testing.T) {
	for _, text := range []string{"", "ssh://git@github.com", "http://git.example.com/o/p", "ssh://-oProxyCommand=x/o/p", "ssh://git@host/${X}", "ssh://git@host/o p"} {
		if _, err := ParseURL(text); err == nil {
			t.Errorf("took %q", text)
		}
	}
	if _, err := ParseURL("git@github.com:o/p.git"); err == nil || !strings.Contains(err.Error(), "ssh://git@github.com/o/p.git") {
		t.Errorf("no ssh:// form in: %v", err)
	}
	if _, err := ParseURL("https://ada:hunter2@git.example.com/o/p"); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("a URL with a password: %v", err)
	}
}

func TestKeysForReadsALineAsSSHDoes(t *testing.T) {
	k := newKey(t, 1)
	u := parse(t, "ssh://git@git.example.com:2222/o/p")
	for line, want := range map[string]int{
		"[git.example.com]:2222 " + k.text():                               1,
		"other.example.com,[git.example.com]:2222 " + k.text():             1,
		knownhosts.HashHostname("[git.example.com]:2222") + " " + k.text(): 1,
		"[*.example.com]:2222 " + k.text():                                 1,
		"git.example.com " + k.text():                                      0,
		"# [git.example.com]:2222 " + k.text():                             0,
	} {
		if got, err := KeysFor(u, []string{line}); err != nil || len(got) != want {
			t.Errorf("%s: %v, %v", line, got, err)
		}
	}
	if _, err := KeysFor(u, []string{"git.example.com " + k.text(), "nonsense"}); err == nil || !strings.Contains(err.Error(), "known_hosts line 2") {
		t.Errorf("a line that is not one: %v", err)
	}
}

func TestFluxLinesNeedsAKeyForAnyHostButGitHub(t *testing.T) {
	other := []string{"other.example.com " + newKey(t, 1).text()}
	lines, err := FluxLines(parse(t, "ssh://git@github.com/o/p"), other)
	if err != nil || !slices.Equal(lines, append(slices.Clone(other), GitHubLines()...)) || len(GitHubLines()) != 3 {
		t.Errorf("github.com without a key: %v, %v", lines, err)
	}
	own := []string{"github.com " + newKey(t, 2).text()}
	if lines, err := FluxLines(parse(t, "ssh://git@github.com/o/p"), own); err != nil || !slices.Equal(lines, own) {
		t.Errorf("github.com with a key: %v, %v", lines, err)
	}
	for _, url := range []string{"ssh://git@git.example.com/o/p", "ssh://git@github.com:2222/o/p"} {
		if _, err := FluxLines(parse(t, url), other); !errors.Is(err, ErrNoKeys) {
			t.Errorf("%s: %v", url, err)
		}
	}
}

func TestFluxLinesRefusesAKeyTypeFluxCannotRead(t *testing.T) {
	u := parse(t, "ssh://git@git.example.com/o/p")
	good := "git.example.com " + newKey(t, 1).text()
	for _, line := range []string{"git.example.com ssh-mldsa44-ed25519 AAAA", "@cert-authority other.example.com ssh-mldsa44-ed25519 AAAA"} {
		if _, err := FluxLines(u, []string{good, line}); err == nil || !strings.Contains(err.Error(), "known_hosts line 2: Flux can't read a key of the type ssh-mldsa44-ed25519") {
			t.Errorf("%s: %v", line, err)
		}
	}
}

func TestUpdateReplacesTheKeyOfAHashedLine(t *testing.T) {
	old, now := newKey(t, 1), newKey(t, 2)
	c, err := Update(parse(t, "ssh://git@git.example.com/o/p"), []string{knownhosts.HashHostname("git.example.com") + " " + old.text()}, []Key{now})
	if want := []string{"git.example.com " + now.text()}; err != nil || !slices.Equal(c.Lines, want) {
		t.Errorf("%v\n%s", err, strings.Join(c.Lines, "\n"))
	}
}

func TestUpdateChangesOnlyTheHostsLines(t *testing.T) {
	old, kept, added := newKey(t, 1), newKey(t, 2), newKey(t, 3)
	u := parse(t, "ssh://git@git.example.com/o/p")
	c, err := Update(u, []string{
		"# ours",
		"git.example.com " + old.text(),
		"git.example.com " + kept.text() + " by hand",
		"mirror.example.com,git.example.com " + old.text(),
		"other.example.com " + old.text(),
		"*.example.com " + old.text(),
		"@cert-authority git.example.com " + old.text(),
	}, []Key{kept, added})
	want := []string{
		"# ours",
		"git.example.com " + kept.text() + " by hand",
		"mirror.example.com " + old.text(),
		"other.example.com " + old.text(),
		"*.example.com " + old.text(),
		"@cert-authority git.example.com " + old.text(),
		"git.example.com " + added.text(),
	}
	if err != nil || !slices.Equal(c.Lines, want) {
		t.Fatalf("%v\n%s", err, strings.Join(c.Lines, "\n"))
	}
	if again, err := Update(u, c.Lines, []Key{kept, added}); err != nil || again.Changed() || !slices.Equal(again.Lines, want) {
		t.Errorf("a second update changes %+v, %v", again, err)
	}
}

func TestUpdateTakesOutTheOldKeyOfALineWithATabAfterTheNames(t *testing.T) {
	old, now := newKey(t, 1), newKey(t, 2)
	u := parse(t, "ssh://git@git.example.com/o/p")
	c, err := Update(u, []string{
		"git.example.com\t" + old.text(),
		"mirror.example.com,git.example.com\t" + old.text(),
	}, []Key{now})
	want := []string{"mirror.example.com\t" + old.text(), "git.example.com " + now.text()}
	if err != nil || !slices.Equal(c.Lines, want) {
		t.Errorf("%v\n%s", err, strings.Join(c.Lines, "\n"))
	}
}

func TestFetchKeysAsksGitHubsAPIAndAnyOtherHostItself(t *testing.T) {
	a, b := newKey(t, 1), newKey(t, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/meta" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ssh_keys": []string{a.text(), b.text()}})
	}))
	t.Cleanup(server.Close)
	bin, calls := t.TempDir(), filepath.Join(t.TempDir(), "calls")
	scan := "#!/bin/sh\necho \"$*\" >" + calls + "\ncase \"$*\" in *silent*) exit 0 ;; esac\necho '# banner'\necho '[git.example.com]:2222 ssh-mldsa44-ed25519 AAAA'\necho '[git.example.com]:2222 " + a.text() + "'\n"
	tooltest.WriteProgram(t, filepath.Join(bin, "ssh-keyscan"), scan)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	env, github := tooltest.Env(t, t.TempDir()), release.GitHub{API: server.URL}

	keys, err := FetchKeys(context.Background(), env, github, parse(t, "ssh://git@github.com/o/p"))
	if err != nil || len(keys) != 2 || !has(keys, a) || !has(keys, b) {
		t.Errorf("GitHub's: %v, %v", keys, err)
	}
	if _, err := os.Stat(calls); err == nil {
		t.Error("scanned github.com")
	}
	keys, err = FetchKeys(context.Background(), env, github, parse(t, "ssh://git@git.example.com:2222/o/p"))
	if err != nil || len(keys) != 1 || !has(keys, a) {
		t.Errorf("another host's: %v, %v", keys, err)
	}
	if raw, _ := os.ReadFile(calls); string(raw) != "-T 10 -p 2222 -- git.example.com\n" {
		t.Errorf("ssh-keyscan ran with %s", raw)
	}
	if _, err := FetchKeys(context.Background(), env, github, parse(t, "ssh://git@[2001:db8::1]:2222/o/p")); err != nil {
		t.Errorf("a host with an IPv6 address: %v", err)
	}
	if raw, _ := os.ReadFile(calls); string(raw) != "-T 10 -p 2222 -- 2001:db8::1\n" {
		t.Errorf("ssh-keyscan ran with %s", raw)
	}
	if keys, err := FetchKeys(context.Background(), env, github, parse(t, "ssh://git@silent.example.com/o/p")); err == nil {
		t.Errorf("a host that says nothing has %v", keys)
	}
}

func TestFetchKeysStopsWhenItsContextIsCancelledWhileGitHubStalls(t *testing.T) {
	ctx, github := releasetest.StalledGitHub(t)
	_, err := FetchKeys(ctx, tooltest.Env(t, t.TempDir()), github, parse(t, "ssh://git@github.com/o/p"))
	if !errors.Is(err, context.Canceled) {
		t.Errorf("want the cancelled context's error, got %v", err)
	}
}

func TestRemoteTakesOriginElseTheBranchsUpstream(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	root := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", root, "-c", "user.name=T", "-c", "user.email=t@example.com"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	remote := func() (NamedRemote, error) { return Remote(context.Background(), tooltest.Env(t, root)) }
	git("init", "-q", "-b", "main")
	if r, err := remote(); err == nil {
		t.Errorf("a checkout without a remote has %v", r)
	}

	git("commit", "-q", "--allow-empty", "-m", "x")
	git("remote", "add", "forge", "git@git.example.com:org/p.git")
	git("update-ref", "refs/remotes/forge/main", "HEAD")
	git("branch", "-q", "--set-upstream-to", "forge/main")
	if r, err := remote(); err != nil || r.Name != "forge" || r.URL.String() != "ssh://git@git.example.com/org/p.git" {
		t.Errorf("the upstream's: %v, %v", r, err)
	}

	git("remote", "add", "origin", "ssh://git@git.example.com:2222/org/p")
	if r, err := remote(); err != nil || r.Name != "origin" || r.URL.String() != "ssh://git@git.example.com:2222/org/p" {
		t.Errorf("origin's: %v, %v", r, err)
	}
	for address, want := range map[string]string{
		"https://github.com/org/p":           "ssh://git@github.com/org/p.git",
		"https://github.com/org/p.js.git":    "ssh://git@github.com/org/p.js.git",
		"git@github.com:org/p.git":           "ssh://git@github.com/org/p.git",
		"forge@git.example.com:a/b/p":        "ssh://forge@git.example.com/a/b/p",
		"git@git.example.com:/srv/git/p.git": "ssh://git@git.example.com/srv/git/p.git",
	} {
		git("remote", "set-url", "origin", address)
		if r, err := remote(); err != nil || r.URL.String() != want {
			t.Errorf("%s: %v, %v", address, r, err)
		}
	}
	for address, says := range map[string]string{
		"https://git.example.com/org/p.git": "over HTTPS", "https://github.com.example.com/org/p": "over HTTPS",
		"https://ada:hunter2@github.com/o/p": "over HTTPS", "/srv/git/p.git": "not an SSH address",
	} {
		git("remote", "set-url", "origin", address)
		if _, err := remote(); err == nil || !strings.Contains(err.Error(), says) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: %v", says, err)
		}
	}
}

func TestUpdateNamesTheLinesItLeavesThatStillTrustAnotherKeyForTheHost(t *testing.T) {
	old, now := newKey(t, 1), newKey(t, 2)
	u := parse(t, "ssh://git@git.example.com/o/p")
	c, err := Update(u, []string{
		"git.example.com " + old.text(),
		"*.example.com " + old.text(),
		"git.example.com,!x.example.com\t" + old.text(),
		"*.example.com " + now.text(),
		"*.example.org " + old.text(),
		"@cert-authority git.example.com " + old.text(),
	}, []Key{now})
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, l := range c.Left {
		left = append(left, l.String())
	}
	if want := []string{"*.example.com " + old.String(), "git.example.com,!x.example.com " + old.String()}; !slices.Equal(left, want) {
		t.Errorf("left %q, want %q", left, want)
	}
	if c.Changed() != true || len(c.Removed) != 1 {
		t.Errorf("changed %+v", c)
	}
}
