// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// verify.go checks a release before Run trusts it: the platform's artifact by its cosign signature from
// the release workflow, run on the release's tag at a commit on main.

package update

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// PlatformArtifact is where the release workflow publishes and signs the platform's Kubernetes artifact.
const PlatformArtifact = "oci://ghcr.io/" + Repository + "/kubernetes"

// Verifier checks a release of the platform before Run trusts it.
type Verifier interface {
	// Platform returns the digest of the version's artifact at PlatformArtifact, once its signature verifies.
	Platform(version string) (string, error)
}

// Sigstore verifies a release with cosign, against the identity of the release workflow.
type Sigstore struct {
	// Root is the project's folder; cosign runs there, at the version the project pins.
	Root    string
	GitHub  GitHub
	Digests Digests
	// Cosign runs cosign with args in dir and returns what it printed.
	Cosign func(dir string, args ...string) ([]byte, error)
}

// Platform reads the digest the version's tag names on ghcr.io and verifies the signature on that digest.
func (s Sigstore) Platform(version string) (string, error) {
	commit, err := s.GitHub.CommitOnMain(version)
	if err != nil {
		return "", err
	}
	digest, err := s.Digests.Digest(PlatformArtifact, version, false)
	if err != nil {
		return "", err
	}
	ref := strings.TrimPrefix(PlatformArtifact, "oci://") + "@" + digest
	if out, err := s.Cosign(s.Root, append(append([]string{"verify"}, identity(version, commit)...), ref)...); err != nil {
		return "", fmt.Errorf("cosign does not verify %s: %s", ref, said(out, err))
	}
	return digest, nil
}

// identity is cosign's flags for the release workflow of Repository, run on the version's tag at commit.
func identity(version, commit string) []string {
	return []string{
		"--certificate-oidc-issuer", "https://token.actions.githubusercontent.com",
		"--certificate-identity", "https://github.com/" + Repository + "/.github/workflows/release.yaml@refs/tags/" + version,
		"--certificate-github-workflow-repository", Repository,
		"--certificate-github-workflow-ref", "refs/tags/" + version,
		"--certificate-github-workflow-sha", commit,
	}
}

// said is what a failed command printed, or its error when it printed nothing.
func said(out []byte, err error) string {
	if text := strings.TrimSpace(string(out)); text != "" {
		return text
	}
	return err.Error()
}

// Cosign runs the cosign the project in dir pins, through mise.
func Cosign(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("mise", append([]string{"exec", "--", "cosign"}, args...)...)
	cmd.Dir, cmd.Env = dir, os.Environ()
	return cmd.CombinedOutput()
}
