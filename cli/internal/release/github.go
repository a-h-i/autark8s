// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// github.go reads the platform's repository on GitHub: the releases update finds the target and the versions
// between in, the commit a release's tag names, a release's assets and their attestations, and GitHub's own SSH host keys.

package release

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"time"
)

// Release is one release GitHub lists.
type Release struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

// Unreachable is the error of a server that gave no answer: no connection, a fault of its own, or too many requests.
type Unreachable struct {
	Err error
	// after is how long the server asked to be left alone.
	after time.Duration
}

func (u Unreachable) Error() string { return u.Err.Error() }
func (u Unreachable) Unwrap() error { return u.Err }

// attempts is how often GitHub's API is asked a question that it does not answer.
const attempts = 3

// limits are how long one attempt may take, how long all of them with the waits between them, and the shortest first wait.
var limits = struct{ attempt, total, wait time.Duration }{10 * time.Second, 45 * time.Second, time.Second}

// Releases lists the releases of the platform's repository.
type Releases interface {
	List() ([]Release, error)
}

// GitHub reads releases from the GitHub API.
type GitHub struct {
	// API is the API's base URL; empty is https://api.github.com.
	API string
	// Web is the base URL of release downloads; empty is https://github.com.
	Web string
}

// List returns every published release.
func (g GitHub) List() ([]Release, error) {
	var all []Release
	for page := 1; ; page++ {
		var batch []Release
		if _, err := g.get(context.Background(), fmt.Sprintf("repos/%s/releases?per_page=100&page=%d", Repository, page), &batch); err != nil {
			return nil, fmt.Errorf("list the releases of %s: %w", Repository, err)
		}
		if len(batch) == 0 {
			return all, nil
		}
		all = append(all, batch...)
	}
}

var commitSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Branch returns the branch the tag's commit is on, and the commit: main, or else the release branch of the
// tag's own minor line, release/vX.Y. A tag on neither, or a question GitHub does not answer, is an error.
func (g GitHub) Branch(tag string) (string, string, error) {
	return g.BranchIn(context.Background(), Repository, tag)
}

// BranchIn is Branch for a tag of another repository, as <owner>/<repo>.
func (g GitHub) BranchIn(ctx context.Context, repository, tag string) (string, string, error) {
	line, err := LineBranch(tag)
	if err != nil {
		return "", "", err
	}
	ctx, cancel := context.WithTimeout(ctx, limits.total)
	defer cancel()
	for _, branch := range []string{"main", line} {
		commit, on, err := g.commitOn(ctx, repository, branch, tag)
		if err != nil {
			return "", "", err
		}
		if on {
			return branch, commit, nil
		}
	}
	return "", "", fmt.Errorf("%s is on neither the main branch nor %s of %s", tag, line, repository)
}

var tagPattern = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?$`)

// ParseTag reads a release tag, vX.Y.Z with an optional pre-release suffix, into its numbers and the suffix.
func ParseTag(tag string) (nums [3]int, extra string, err error) {
	m := tagPattern.FindStringSubmatch(tag)
	if m == nil {
		return nums, "", fmt.Errorf("%q is not a release tag (vX.Y.Z)", tag)
	}
	for i := range nums {
		nums[i], _ = strconv.Atoi(m[i+1])
	}
	return nums, m[4], nil
}

// LineBranch is the release branch of the minor line a release tag is in.
func LineBranch(tag string) (string, error) {
	nums, _, err := ParseTag(tag)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("release/v%d.%d", nums[0], nums[1]), nil
}

// commitOn returns the commit tag names in repository and whether it is on branch.
func (g GitHub) commitOn(ctx context.Context, repository, branch, tag string) (string, bool, error) {
	var body struct {
		Status    string `json:"status"`
		MergeBase struct {
			SHA string `json:"sha"`
		} `json:"merge_base_commit"`
	}
	if _, err := g.get(ctx, fmt.Sprintf("repos/%s/compare/%s...%s?per_page=1", repository, url.PathEscape(branch), url.PathEscape(tag)), &body); err != nil {
		return "", false, fmt.Errorf("cannot ask GitHub whether %s is on %s: %w", tag, branch, err)
	}
	if (body.Status != "behind" && body.Status != "identical") || !commitSHA.MatchString(body.MergeBase.SHA) {
		return "", false, nil
	}
	return body.MergeBase.SHA, true, nil
}

// Download writes the release asset to path and returns its sha256, in hex.
func (g GitHub) Download(tag, asset, path string) (string, error) {
	base := g.Web
	if base == "" {
		base = WebBase
	}
	address := AssetURL(base, tag, asset)
	resp, err := http.Get(address)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download %s: GitHub answered %s", address, resp.Status)
	}
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, sum), resp.Body); err != nil {
		return "", fmt.Errorf("download %s: %w", address, err)
	}
	return hex.EncodeToString(sum.Sum(nil)), f.Close()
}

// Attestations returns the Sigstore bundles of the attestations GitHub holds for the sha256 in hex, in the repository.
func (g GitHub) Attestations(sum string) ([]json.RawMessage, error) {
	var body struct {
		Attestations []struct {
			Bundle json.RawMessage `json:"bundle"`
		} `json:"attestations"`
	}
	status, err := g.get(context.Background(), fmt.Sprintf("repos/%s/attestations/sha256:%s", Repository, sum), &body)
	if status == http.StatusNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("cannot ask GitHub for the attestations of sha256:%s: %w", sum, err)
	}
	bundles := make([]json.RawMessage, len(body.Attestations))
	for i, a := range body.Attestations {
		bundles[i] = a.Bundle
	}
	return bundles, nil
}

// HostKeys returns the SSH host keys of github.com, each as its type and its base64.
func (g GitHub) HostKeys(ctx context.Context) ([]string, error) {
	var body struct {
		Keys []string `json:"ssh_keys"`
	}
	if _, err := g.get(ctx, "meta", &body); err != nil {
		return nil, fmt.Errorf("cannot ask GitHub for its SSH host keys: %w", err)
	}
	return body.Keys, nil
}

// get decodes the JSON GitHub's API answers at path into v; it returns the answer's status, and an error for any but 200.
// It asks again when GitHub is Unreachable, within limits.
func (g GitHub) get(ctx context.Context, path string, v any) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, limits.total)
	defer cancel()
	for attempt := 1; ; attempt++ {
		status, err := g.ask(ctx, path, v)
		silent, ok := errors.AsType[Unreachable](err)
		if !ok {
			return status, err
		}
		if attempt < attempts && pause(ctx, max(backoff(attempt, rand.Float64()), silent.after)) {
			continue
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			return 0, ctx.Err()
		}
		if attempt > 1 {
			silent.Err = fmt.Errorf("after %d attempts: %w", attempt, silent.Err)
		}
		return status, silent
	}
}

// backoff is the wait after an attempt: the first wait, doubled after each one, and up to half as much again, as random, from 0 to 1, says.
func backoff(attempt int, random float64) time.Duration {
	wait := limits.wait << (attempt - 1)
	return wait + time.Duration(random*float64(wait)/2)
}

// pause waits, and says whether it did: not when ctx would end, or ends, before.
func pause(ctx context.Context, wait time.Duration) bool {
	if deadline, limited := ctx.Deadline(); limited && time.Until(deadline) <= wait {
		return false
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(wait):
		return true
	}
}

// ask is one attempt of get, with GITHUB_TOKEN when it is set.
func (g GitHub) ask(ctx context.Context, path string, v any) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, limits.attempt)
	defer cancel()
	base := g.API
	if base == "" {
		base = "https://api.github.com"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/"+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if token := os.Getenv("GITHUB_TOKEN"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, Unreachable{Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, refusal(resp)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, Unreachable{Err: fmt.Errorf("GitHub's answer stopped halfway: %w", err)}
	}
	return resp.StatusCode, json.Unmarshal(body, v)
}

// refusal is the error for an answer that is not a 200, Unreachable when asking later may help; one over GitHub's request limit says when to try again,
// and how to raise the limit when no GITHUB_TOKEN is set.
func refusal(resp *http.Response) error {
	if resp.Header.Get("X-RateLimit-Remaining") != "0" || resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusTooManyRequests {
		err := fmt.Errorf("GitHub answered %s", resp.Status)
		if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
			after, unsaid := strconv.Atoi(resp.Header.Get("Retry-After"))
			if unsaid != nil {
				return Unreachable{Err: err}
			}
			wait := time.Duration(after) * time.Second
			return Unreachable{Err: fmt.Errorf("%w; try again %s", err, past(time.Now().Add(wait))), after: wait}
		}
		return err
	}
	wait, after := "later", time.Duration(0)
	if seconds, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
		reset := time.Unix(seconds, 0)
		wait, after = past(reset), time.Until(reset)
	}
	if os.Getenv("GITHUB_TOKEN") == "" {
		wait += ", or set GITHUB_TOKEN to a GitHub token, which has a higher limit"
	}
	return Unreachable{Err: fmt.Errorf("GitHub answered %s: its limit on requests is reached; try again %s", resp.Status, wait), after: after}
}

// past is the first whole minute by which t has come, as "after 15:04".
func past(t time.Time) string { return "after " + t.Add(59*time.Second).Format("15:04") }
