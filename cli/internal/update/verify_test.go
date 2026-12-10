// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

const tagCommit = "8e15c9257a233ac455883114ff6787857a4b5873"

// fakeGitHub answers the compare of main with each tag: status, at tagCommit.
func fakeGitHub(t *testing.T, status string, routes map[string]http.HandlerFunc) update.GitHub {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/a-h-i/autark8s/compare/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"status": %q, "merge_base_commit": {"sha": %q}}`, status, tagCommit)
	})
	for path, h := range routes {
		mux.HandleFunc(path, h)
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return update.GitHub{API: server.URL}
}

// fakeCosign records each run, and fails with said when it is set.
type fakeCosign struct {
	said string
	runs [][]string
}

func (c *fakeCosign) run(_ string, args ...string) ([]byte, error) {
	c.runs = append(c.runs, args)
	if c.said != "" {
		return []byte(c.said + "\n"), errors.New("exit status 1")
	}
	return nil, nil
}

// flag returns the value after name in args.
func flag(args []string, name string) string {
	if i := slices.Index(args, name); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

func TestThePlatformsDigestIsVerifiedAgainstTheReleaseWorkflowOnTheTagAtItsCommit(t *testing.T) {
	cosign := &fakeCosign{}
	s := update.Sigstore{GitHub: fakeGitHub(t, "behind", nil), Digests: &fakeDigests{}, Cosign: cosign.run}
	digest, err := s.Platform("v0.0.3")
	if err != nil {
		t.Fatal(err)
	}
	if digest != digestOf("v0.0.3") || len(cosign.runs) != 1 {
		t.Fatalf("digest %s after %d runs of cosign", digest, len(cosign.runs))
	}
	args := cosign.runs[0]
	if args[0] != "verify" || args[len(args)-1] != "ghcr.io/a-h-i/autark8s/kubernetes@"+digest {
		t.Errorf("cosign %v does not verify the digest", args)
	}
	for name, want := range map[string]string{
		"--certificate-identity":                   "https://github.com/a-h-i/autark8s/.github/workflows/release.yaml@refs/tags/v0.0.3",
		"--certificate-oidc-issuer":                "https://token.actions.githubusercontent.com",
		"--certificate-github-workflow-repository": "a-h-i/autark8s",
		"--certificate-github-workflow-ref":        "refs/tags/v0.0.3",
		"--certificate-github-workflow-sha":        tagCommit,
	} {
		if got := flag(args, name); got != want {
			t.Errorf("%s %q, want %q", name, got, want)
		}
	}
}

func TestAReleaseWhoseTagIsNotOnMainIsNotVerified(t *testing.T) {
	cosign := &fakeCosign{}
	s := update.Sigstore{GitHub: fakeGitHub(t, "diverged", nil), Digests: &fakeDigests{}, Cosign: cosign.run}
	if _, err := s.Platform("v0.0.3"); err == nil || !strings.Contains(err.Error(), "main") {
		t.Errorf("error %v, want one saying the tag is not on main", err)
	}
	if len(cosign.runs) != 0 {
		t.Error("cosign ran")
	}
}

func TestAnArtifactCosignRefusesIsNotVerifiedAndTheErrorSaysWhatCosignSaid(t *testing.T) {
	cosign := &fakeCosign{said: "Error: no matching signatures"}
	s := update.Sigstore{GitHub: fakeGitHub(t, "behind", nil), Digests: &fakeDigests{}, Cosign: cosign.run}
	if _, err := s.Platform("v0.0.3"); err == nil || !strings.Contains(err.Error(), "no matching signatures") {
		t.Errorf("error %v, want cosign's", err)
	}
}
