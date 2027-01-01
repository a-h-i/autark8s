// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package release_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/release"
)

func TestCollectionURLIsParsedBackAndMovedToAnotherRelease(t *testing.T) {
	for _, tag := range []string{"v0.1.0", "v0.1.0-rc.1", "v12.3.45"} {
		url := release.CollectionURL(tag)
		got, ok := release.CollectionTag(url)
		if !ok || got != tag {
			t.Errorf("CollectionTag(%q) = %q, %v; want %q", url, got, ok, tag)
		}
		moved, err := release.WithCollectionTag(url, "v0.2.0")
		if err != nil || moved != release.CollectionURL("v0.2.0") {
			t.Errorf("WithCollectionTag(%q) = %q, %v; want %q", url, moved, err, release.CollectionURL("v0.2.0"))
		}
		if !release.NamesCollection(url) {
			t.Errorf("NamesCollection(%q) = false", url)
		}
	}
}

func TestCollectionURLIsTheReleaseAsset(t *testing.T) {
	want := "https://github.com/a-h-i/autark8s/releases/download/v0.1.0/autark8s-host-0.1.0.tar.gz"
	if got := release.CollectionURL("v0.1.0"); got != want {
		t.Errorf("CollectionURL = %q, want %q", got, want)
	}
	if got := release.AssetURL(release.WebBase, "v0.1.0", release.CollectionAsset("v0.1.0")); got != want {
		t.Errorf("AssetURL = %q, want %q", got, want)
	}
}

func TestWithCollectionTagRefusesAnotherURL(t *testing.T) {
	if _, err := release.WithCollectionTag("https://example.com/host.tar.gz", "v0.2.0"); err == nil {
		t.Error("a URL that is not a release asset was accepted")
	}
	if _, ok := release.CollectionTag("../dist/autark8s-host-0.0.0.tar.gz"); ok {
		t.Error("a folder's tarball was read as a release's")
	}
}

func TestDocsURL(t *testing.T) {
	for tag, want := range map[string]string{
		"v0.1.0":      "https://autark8s.org/docs/v0.1",
		"v0.1.0-rc.1": "https://autark8s.org/docs/v0.1",
		"0.2.7":       "https://autark8s.org/docs/v0.2",
		"":            "https://autark8s.org/docs/latest",
		"dev":         "https://autark8s.org/docs/latest",
	} {
		if got := release.DocsURL(tag); got != want {
			t.Errorf("DocsURL(%q) = %q, want %q", tag, got, want)
		}
	}
}

func flag(args []string, name string) string {
	for i, a := range args {
		if a == name {
			return args[i+1]
		}
	}
	return ""
}

func TestFluxAcceptsTheIdentityCosignChecks(t *testing.T) {
	signer := release.FluxSigner(release.PlatformArtifact)
	if signer == nil {
		t.Fatal("no signer for the platform's artifact")
	}
	issuer, subject := regexp.MustCompile(signer.Issuer), regexp.MustCompile(signer.Subject)
	for _, tag := range []string{"v0.1.0", "v0.1.0-rc.1"} {
		args := release.CosignIdentity(tag, "abc")
		if !issuer.MatchString(flag(args, "--certificate-oidc-issuer")) || !subject.MatchString(flag(args, "--certificate-identity")) {
			t.Errorf("Flux's regexps %+v do not match cosign's identity %v", signer, args)
		}
	}
	if subject.MatchString(flag(release.CosignIdentity("main", "abc"), "--certificate-identity")) {
		t.Error("Flux accepts a branch")
	}
}

func TestOnlyAGhcrArtifactHasASigner(t *testing.T) {
	if release.FluxSigner("oci://registry.example.com/x/kubernetes") != nil {
		t.Error("a mirror has a signer")
	}
	if owner, repo, ok := release.ParseArtifact("oci://ghcr.io/some-owner/re.po/kubernetes"); !ok || owner != "some-owner" || repo != "re.po" {
		t.Errorf("ParseArtifact = %q, %q, %v", owner, repo, ok)
	}
}

func TestModulesAreFetchedByTheDigestVerifiedForATag(t *testing.T) {
	tag, ok := release.ModuleTag(release.ModuleArtifact + "?tag=v0.1.0")
	if !ok || tag != "v0.1.0" {
		t.Errorf("ModuleTag = %q, %v", tag, ok)
	}
	for _, other := range []string{release.ModuleArtifact, release.ModuleArtifact + "?digest=sha256:aa", "oci://registry.example.com/tofu?tag=v0.1.0", "../tofu"} {
		if _, ok := release.ModuleTag(other); ok {
			t.Errorf("ModuleTag(%q) names a release", other)
		}
	}
	if got, want := release.ModuleByDigest("sha256:aa"), "oci://ghcr.io/a-h-i/autark8s/tofu?digest=sha256:aa"; got != want {
		t.Errorf("ModuleByDigest = %q, want %q", got, want)
	}
}

func TestAModuleSourceIsSplitAndJoinedAtTheDoubleSlash(t *testing.T) {
	for source, want := range map[string][2]string{
		release.ModuleArtifact + "//cluster?tag=v0.1.0": {release.ModuleArtifact, "cluster"},
		"oci://example.com/x/tofu?tag=v1":               {"oci://example.com/x/tofu", "tofu"},
		"../modules/cluster-host":                       {"../modules/cluster-host", "cluster-host"},
		"git::https://example.com/r.git//m/cluster":     {"git::https://example.com/r.git", "m/cluster"},
	} {
		if pkg, module := release.SplitModuleSource(source); pkg != want[0] || module != want[1] {
			t.Errorf("SplitModuleSource(%q) = %q, %q; want %q, %q", source, pkg, module, want[0], want[1])
		}
	}
	if got, want := release.ModuleSource(release.ModuleArtifact+"/?tag=v0.1.0&x=y", "cluster"), release.ModuleArtifact+"//cluster?tag=v0.1.0&x=y"; got != want {
		t.Errorf("ModuleSource = %q, want %q", got, want)
	}
	if got, want := release.ModuleSource("oci://example.com/tofu", "cluster"), "oci://example.com/tofu//cluster"; got != want {
		t.Errorf("ModuleSource without a query = %q, want %q", got, want)
	}
}

func TestAQueryKeyIsReadAndReplacedInPlaceKeepingTheOthers(t *testing.T) {
	const source = release.ModuleArtifact + "//cluster?a=1&tag=v0.1.0&b=2"
	if got := release.QueryValue(source, "tag"); got != "v0.1.0" {
		t.Errorf("QueryValue = %q", got)
	}
	if got := release.QueryValue(source, "none"); got != "" {
		t.Errorf("QueryValue of a missing key = %q", got)
	}
	if got, err := release.ReplaceQuery(source, "tag", "digest", "sha256:aa"); err != nil || got != release.ModuleArtifact+"//cluster?a=1&digest=sha256:aa&b=2" {
		t.Errorf("ReplaceQuery = %q, %v", got, err)
	}
	if got, err := release.SetQuery(source, "tag", "v0.2.0"); err != nil || got != release.ModuleArtifact+"//cluster?a=1&tag=v0.2.0&b=2" {
		t.Errorf("SetQuery = %q, %v", got, err)
	}
	for _, bad := range []string{"oci://x/tofu", "oci://x/tofu?a=1"} {
		if _, err := release.SetQuery(bad, "tag", "v1"); err == nil {
			t.Errorf("SetQuery(%q) accepted a source without the key", bad)
		}
	}
}

func TestModuleTagTakesTheLastOfARepeatedKey(t *testing.T) {
	if tag, ok := release.ModuleTag(release.ModuleArtifact + "?tag=v0.1.0&tag=v0.2.0"); !ok || tag != "v0.2.0" {
		t.Errorf("ModuleTag = %q, %v", tag, ok)
	}
}

func TestLineBranchIsBuiltFromTheNumbersOfTheTag(t *testing.T) {
	if got, err := release.LineBranch("v01.2.3"); err != nil || got != "release/v1.2" {
		t.Errorf("LineBranch = %q, %v", got, err)
	}
	if _, err := release.LineBranch("1.2.3"); err == nil {
		t.Error("accepted a tag without v")
	}
}

func TestGitHubIsUnreachableWhenAskingLaterMayHelp(t *testing.T) {
	release.ShortenLimits(t, time.Second, 2*time.Second)
	for status, want := range map[int]bool{http.StatusServiceUnavailable: true, http.StatusTooManyRequests: true, http.StatusNotFound: false, http.StatusForbidden: false} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		_, err := (release.GitHub{API: server.URL}).List()
		server.Close()
		if _, silent := errors.AsType[release.Unreachable](err); silent != want {
			t.Errorf("%d: unreachable is %v, want %v: %v", status, silent, want, err)
		}
	}
	closed := httptest.NewServer(nil)
	closed.Close()
	_, err := (release.GitHub{API: closed.URL}).List()
	if _, silent := errors.AsType[release.Unreachable](err); !silent {
		t.Errorf("a refused connection is not unreachable: %v", err)
	}
}
