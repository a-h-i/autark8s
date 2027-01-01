// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package platform gives the platform's Kubernetes files for the release a cluster pins: verified, pulled once into a
// cache, and laid out with the project's own as Flux builds them.
package platform

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// FolderVar is the variable that names a folder to take the platform's files from, instead of the pinned release.
const FolderVar = "AUTARK8S_PLATFORM"

var (
	digestPattern  = regexp.MustCompile(`^sha256:([0-9a-f]{64})$`)
	releasePattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$`)
)

// identity is one signer Flux accepts: regexps over the issuer and the subject of its certificate.
type identity struct {
	Issuer  string `yaml:"issuer"`
	Subject string `yaml:"subject"`
}

// source is the OCIRepository of a cluster's entry file.
type source struct {
	Kind string `yaml:"kind"`
	Spec struct {
		URL string `yaml:"url"`
		Ref struct {
			Tag    string `yaml:"tag"`
			Digest string `yaml:"digest"`
		} `yaml:"ref"`
		Insecure bool `yaml:"insecure"`
		Verify   *struct {
			Provider   string     `yaml:"provider"`
			SecretRef  any        `yaml:"secretRef"`
			Identities []identity `yaml:"matchOIDCIdentity"`
		} `yaml:"verify"`
	} `yaml:"spec"`
}

// Unreached holds why a release could not be fetched, by the key of its source, so that the next cluster with the same
// source is told so and does not wait again.
type Unreached map[string]error

// Compose lays out in the new folder dir the tree Flux builds the cluster from: the project's kubernetes/ folder, with the
// platform's files as kubernetes/autark8s/.
func Compose(ctx context.Context, env tool.Env, github release.GitHub, unreached Unreached, cluster, dir string) error {
	files, err := Dir(ctx, env, github, unreached, cluster)
	if err != nil {
		return err
	}
	if err := os.CopyFS(filepath.Join(dir, "kubernetes"), os.DirFS(filepath.Join(env.Root(), "kubernetes"))); err != nil {
		return err
	}
	return os.CopyFS(filepath.Join(dir, "kubernetes", "autark8s"), os.DirFS(files))
}

// Dir is the folder that holds the platform's Kubernetes files for the cluster: the one FolderVar names, or the release the
// cluster's entry file pins by digest, verified when the file has a verify block and pulled once into the user's cache.
func Dir(ctx context.Context, env tool.Env, github release.GitHub, unreached Unreached, cluster string) (string, error) {
	if folder := env.Get(FolderVar); folder != "" {
		if info, err := os.Stat(filepath.Join(folder, "cluster")); err != nil || !info.IsDir() {
			return "", fmt.Errorf("%s (%s) is not the platform's kubernetes folder: it has no cluster/", FolderVar, folder)
		}
		return filepath.Abs(folder)
	}
	file := topology.EntryFile(env.Root(), cluster)
	rel, err := filepath.Rel(env.Root(), file)
	if err != nil {
		return "", err
	}
	s, err := readSource(file)
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("no %s", rel)
	} else if err != nil {
		return "", fmt.Errorf("%s: %w", rel, err)
	}
	digest := digestPattern.FindStringSubmatch(s.Spec.Ref.Digest)
	if !strings.HasPrefix(s.Spec.URL, "oci://") || digest == nil {
		return "", fmt.Errorf("%s pins no release by digest", rel)
	}
	parent, err := cacheDir(env)
	if err != nil {
		return "", err
	}
	key, err := s.key()
	if err != nil {
		return "", fmt.Errorf("%s: %w", rel, err)
	}
	cache := filepath.Join(parent, digest[1]+"-"+key)
	if _, err := os.Stat(cache); err == nil {
		return cache, nil
	}
	err = unreached[key]
	if err == nil {
		err = s.fetch(ctx, env, github, cache)
	}
	if err != nil {
		if _, silent := errors.AsType[release.Unreachable](err); silent {
			unreached[key] = err
		}
		return "", fmt.Errorf("%s: %w", rel, err)
	}
	return cache, nil
}

// fetch puts the release in cache once it is verified.
func (s source) fetch(ctx context.Context, env tool.Env, github release.GitHub, cache string) error {
	if err := s.verify(ctx, env, github); err != nil {
		return err
	}
	return s.pull(ctx, env, cache)
}

func readSource(file string) (source, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return source{}, err
	}
	parsed, err := yamledit.Parse(raw)
	if err != nil {
		return source{}, err
	}
	for _, doc := range parsed.Docs() {
		var s source
		if err := doc.Decode(&s); err != nil {
			return source{}, err
		}
		if s.Kind == "OCIRepository" {
			return s, nil
		}
	}
	return source{}, errors.New("it has no OCIRepository")
}

// key is a hash of all that verify and pull read: the address, the tag, the digest, insecure and the verify block.
func (s source) key() (string, error) {
	spec, err := json.Marshal(s.Spec)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(spec)), nil
}

// cacheDir is where the pulled releases are, each in a folder named after its digest and the source's key.
func cacheDir(env tool.Env) (string, error) {
	base := env.Get("XDG_CACHE_HOME")
	if base == "" {
		home := env.Get("HOME")
		if home == "" {
			return "", errors.New("neither XDG_CACHE_HOME nor HOME is set")
		}
		base = filepath.Join(home, ".cache")
	}
	return filepath.Join(base, "autark8s", "kubernetes"), nil
}

// ref is the release by digest, as cosign names it.
func (s source) ref() string {
	return strings.TrimPrefix(s.Spec.URL, "oci://") + "@" + s.Spec.Ref.Digest
}

// unsigned are cosign's exit codes for an artifact without a signature, without a matching one, and with one that has no certificate.
var unsigned = []int{10, 12, 13}

var (
	// finalError is the line with which cosign or flux ends: the first, since what a registry said can hold more lines.
	finalError = regexp.MustCompile(`(?m)^(?:(?:cosign|flux): )?((?:Error: |✗ ).*)$`)
	// request is the first request a line names, and what came of it: what a registry said can only come later.
	request = regexp.MustCompile(`(?:(?:Get|Head|Post) "[^"]*"|(?:GET|HEAD|POST) \S+): (.*)`)
	// noAnswer is a server that can't be reached, has a fault of its own or gets too many requests.
	noAnswer = regexp.MustCompile(`^(?:dial |read |write |EOF|unexpected EOF|context deadline exceeded|net/http: (?:TLS handshake timeout|request canceled)|unexpected status code (?:429|5\d\d) |(?:TOOMANYREQUESTS|UNAVAILABLE)(?:: |$))`)
)

// plainFallback is what comes of the https request that precedes every http one to a registry without TLS.
const plainFallback = "http: server gave HTTP response to HTTPS client; "

// outage is the final error of the tool, cosign or flux, as release.Unreachable when it says that a server did not answer; nil otherwise.
func outage(tool string, err error) error {
	final := finalError.FindStringSubmatch(err.Error())
	if final == nil {
		return nil
	}
	asked := request.FindStringSubmatch(final[1])
	if asked != nil && strings.HasPrefix(asked[1], plainFallback) {
		asked = request.FindStringSubmatch(strings.TrimPrefix(asked[1], plainFallback))
	}
	if asked == nil || !noAnswer.MatchString(asked[1]) {
		return nil
	}
	return release.Unreachable{Err: errors.New(tool + ": " + final[1])}
}

const (
	signatureLimit = time.Minute
	pullLimit      = 2 * time.Minute
)

// overrun is how long cosign may go on after its --timeout, which does not cover the keys that it asks Sigstore for.
var overrun = 5 * time.Second

// cosign runs cosign within limit; one that goes on is stopped, and is an outage.
func cosign(ctx context.Context, env tool.Env, limit time.Duration, args ...string) error {
	limited, cancel := context.WithTimeout(ctx, limit+overrun)
	defer cancel()
	_, err := env.Fetch(limited, "cosign", args...)
	if err != nil && ctx.Err() == nil && limited.Err() != nil {
		return release.Unreachable{Err: fmt.Errorf("cosign did not end in %s: the registry or Sigstore does not answer", limit)}
	}
	return err
}

// verify checks the release with cosign against the identities of the verify block; without a block it checks nothing. A
// release on ghcr.io must also be signed by the workflow run on its tag, at that tag's commit on main or its line's release branch.
func (s source) verify(ctx context.Context, env tool.Env, github release.GitHub) error {
	v := s.Spec.Verify
	if v == nil {
		return nil
	}
	if v.Provider != "cosign" || v.SecretRef != nil || len(v.Identities) == 0 {
		return errors.New("its verify block is not keyless cosign with matchOIDCIdentity, which is all autark8s verifies")
	}
	var bound []string
	if s.Spec.Insecure {
		bound = append(bound, "--allow-insecure-registry", "--allow-http-registry")
	}
	if owner, repo, ok := release.ParseArtifact(s.Spec.URL); ok {
		tag := s.Spec.Ref.Tag
		if !releasePattern.MatchString(tag) {
			return fmt.Errorf("its tag %q is not a release, vX.Y.Z or vX.Y.Z-rc.N", tag)
		}
		repository := owner + "/" + repo
		_, commit, err := github.BranchIn(ctx, repository, tag)
		if err != nil {
			return fmt.Errorf("%s is not verified: %w", s.ref(), err)
		}
		bound = append(bound, "--certificate-github-workflow-repository", repository,
			"--certificate-github-workflow-ref", "refs/tags/"+tag, "--certificate-github-workflow-sha", commit)
	}
	var refused error
	problem := "has no valid signature from the identities of its verify block"
	for _, id := range v.Identities {
		args := append([]string{"verify", "--timeout", signatureLimit.String(), "--certificate-oidc-issuer-regexp", id.Issuer, "--certificate-identity-regexp", id.Subject}, bound...)
		if refused = cosign(ctx, env, signatureLimit, append(args, s.ref())...); refused == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		exited, ok := errors.AsType[*exec.ExitError](refused)
		if ok && slices.Contains(unsigned, exited.ExitCode()) {
			continue
		}
		if silent := outage("cosign", refused); silent != nil {
			refused = silent
		}
		if _, silent := errors.AsType[release.Unreachable](refused); silent {
			return fmt.Errorf("%s could not be verified: %w", s.ref(), refused)
		}
		problem = "could not be verified"
	}
	return fmt.Errorf("%s %s: %w", s.ref(), problem, refused)
}

// pull fetches the release into cache. Of two runs that pull at once, the first to finish keeps the name.
func (s source) pull(ctx context.Context, env tool.Env, cache string) error {
	if err := os.MkdirAll(filepath.Dir(cache), 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(cache), filepath.Base(cache)+".")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	address := s.Spec.URL + "@" + s.Spec.Ref.Digest
	args := []string{"pull", "artifact", address, "--timeout", pullLimit.String(), "--output", tmp}
	if s.Spec.Insecure {
		args = append(args, "--insecure-registry")
	}
	if _, err := env.Fetch(ctx, "flux", args...); err != nil {
		if silent := outage("flux", err); silent != nil {
			err = silent
		}
		return fmt.Errorf("%s could not be fetched: %w", address, err)
	}
	if err := os.Rename(tmp, cache); err != nil {
		if _, taken := os.Stat(cache); taken != nil {
			return err
		}
	}
	return nil
}
