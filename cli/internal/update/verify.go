// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// verify.go checks a release before Run trusts it: the platform's artifact by its cosign signature, and the
// archives of the CLI and of autark8s-tools by their build attestation, each from the release workflow, run on the release's tag at a commit on main.

package update

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// PlatformArtifact is where the release workflow publishes and signs the platform's Kubernetes artifact.
const PlatformArtifact = "oci://ghcr.io/" + Repository + "/kubernetes"

// Verifier checks a release of the platform before Run trusts it.
type Verifier interface {
	// Platform returns the digest of the version's artifact at PlatformArtifact, once its signature verifies.
	Platform(version string) (string, error)
	// CLI returns the path of the version's CLI for this machine, once its archive's build attestation verifies.
	CLI(version string) (string, error)
	// Tools verifies the build attestation of the version's autark8s-tools archive.
	Tools(version string) error
}

// Sigstore verifies a release with cosign, against the identity of the release workflow.
type Sigstore struct {
	// Root is the project's folder; cosign runs there, at the version the project pins.
	Root    string
	GitHub  GitHub
	Digests Digests
	// Cosign runs cosign with args in dir and returns what it printed.
	Cosign func(dir string, args ...string) ([]byte, error)
	// Cache holds each verified CLI, by its archive's sha256; empty is autark8s/cli in the user's cache folder.
	Cache string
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

// CLI downloads the version's archive for this machine, verifies a build attestation GitHub holds for it, and
// returns the CLI unpacked into the cache, in a folder named by the archive's sha256.
func (s Sigstore) CLI(version string) (string, error) {
	cache, err := s.cache()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(cache, ".download-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	asset := fmt.Sprintf("autark8s-%s-%s-%s.tar.gz", strings.TrimPrefix(version, "v"), runtime.GOOS, runtime.GOARCH)
	archive, sum, err := s.fetch(version, asset, work)
	if err != nil {
		return "", err
	}
	bin := filepath.Join(cache, sum, "autark8s")
	if _, err := os.Stat(bin); err == nil {
		return bin, nil
	}
	unpacked := filepath.Join(work, "cli")
	if err := unpackCLI(archive, unpacked); err != nil {
		return "", fmt.Errorf("%s: %w", asset, err)
	}
	// Two runs may unpack at once: the first to finish keeps the folder.
	if err := os.Rename(unpacked, filepath.Join(cache, sum)); err != nil {
		if _, statErr := os.Stat(bin); statErr != nil {
			return "", err
		}
	}
	return bin, nil
}

// Tools downloads the version's autark8s-tools archive and verifies a build attestation GitHub holds for it.
func (s Sigstore) Tools(version string) error {
	work, err := os.MkdirTemp("", "autark8s-tools-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	_, _, err = s.fetch(version, "autark8s-tools-"+strings.TrimPrefix(version, "v")+".tar.gz", work)
	return err
}

// fetch downloads the version's asset into work and verifies its build attestation; it returns the archive and its sha256.
func (s Sigstore) fetch(version, asset, work string) (string, string, error) {
	commit, err := s.GitHub.CommitOnMain(version)
	if err != nil {
		return "", "", err
	}
	archive := filepath.Join(work, asset)
	sum, err := s.GitHub.Download(version, asset, archive)
	if err != nil {
		return "", "", err
	}
	if err := s.attested(version, commit, archive, sum, work); err != nil {
		return "", "", fmt.Errorf("%s (sha256:%s): %w", asset, sum, err)
	}
	return archive, sum, nil
}

// attested verifies one of the attestations GitHub holds for the archive with cosign, as SLSA provenance.
func (s Sigstore) attested(version, commit, archive, sum, work string) error {
	bundles, err := s.GitHub.Attestations(sum)
	if err != nil {
		return err
	}
	if len(bundles) == 0 {
		return errors.New("GitHub holds no attestation of it")
	}
	var refused []string
	for i, b := range bundles {
		bundle := filepath.Join(work, fmt.Sprintf("attestation-%d.json", i))
		if err := os.WriteFile(bundle, b, 0o600); err != nil {
			return err
		}
		args := append([]string{"verify-blob-attestation", "--bundle", bundle, "--type", "https://slsa.dev/provenance/v1"}, identity(version, commit)...)
		out, err := s.Cosign(s.Root, append(args, archive)...)
		if err == nil {
			return nil
		}
		refused = append(refused, said(out, err))
	}
	return fmt.Errorf("cosign verifies none of its %d attestations: %s", len(bundles), strings.Join(refused, "; "))
}

// cache is the folder that holds the verified CLIs.
func (s Sigstore) cache() (string, error) {
	if s.Cache != "" {
		return s.Cache, nil
	}
	base := os.Getenv("XDG_CACHE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".cache")
	}
	return filepath.Join(base, "autark8s", "cli"), nil
}

// unpackCLI writes the archive's bin/autark8s into the new folder dir.
func unpackCLI(archive, dir string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return errors.New("the archive has no bin/autark8s")
		}
		if err != nil {
			return err
		}
		if path.Clean(h.Name) != "bin/autark8s" || h.Typeflag != tar.TypeReg {
			continue
		}
		if err := os.Mkdir(dir, 0o755); err != nil {
			return err
		}
		out, err := os.OpenFile(filepath.Join(dir, "autark8s"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, tr); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	}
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
