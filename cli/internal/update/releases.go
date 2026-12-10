// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// releases.go reads the platform's repository on GitHub: the releases Run finds the target and the versions
// between in, and the commit a release's tag names.

package update

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
)

// Release is one release GitHub lists.
type Release struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

// Releases lists the releases of the platform's repository.
type Releases interface {
	List() ([]Release, error)
}

// Repository is where the platform's releases are.
const Repository = "a-h-i/autark8s"

// GitHub reads releases from the GitHub API.
type GitHub struct {
	// API is the API's base URL; empty is https://api.github.com.
	API string
}

// List returns every published release.
func (g GitHub) List() ([]Release, error) {
	var all []Release
	for page := 1; ; page++ {
		var batch []Release
		if _, err := g.get(fmt.Sprintf("repos/%s/releases?per_page=100&page=%d", Repository, page), &batch); err != nil {
			return nil, fmt.Errorf("list the releases of %s: %w", Repository, err)
		}
		if len(batch) == 0 {
			return all, nil
		}
		all = append(all, batch...)
	}
}

var commitSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// CommitOnMain returns the commit tag names, or an error unless it is on main.
func (g GitHub) CommitOnMain(tag string) (string, error) {
	var body struct {
		Status    string `json:"status"`
		MergeBase struct {
			SHA string `json:"sha"`
		} `json:"merge_base_commit"`
	}
	if _, err := g.get(fmt.Sprintf("repos/%s/compare/main...%s?per_page=1", Repository, url.PathEscape(tag)), &body); err != nil {
		return "", fmt.Errorf("cannot ask GitHub where %s is: %w", tag, err)
	}
	if (body.Status != "behind" && body.Status != "identical") || !commitSHA.MatchString(body.MergeBase.SHA) {
		return "", fmt.Errorf("%s is not on the main branch of %s", tag, Repository)
	}
	return body.MergeBase.SHA, nil
}

// get decodes the JSON GitHub's API answers at path into v, with GITHUB_TOKEN when it is set; it returns
// the answer's status, and an error for any but 200.
func (g GitHub) get(path string, v any) (int, error) {
	base := g.API
	if base == "" {
		base = "https://api.github.com"
	}
	req, err := http.NewRequest(http.MethodGet, base+"/"+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if token := os.Getenv("GITHUB_TOKEN"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	return resp.StatusCode, json.NewDecoder(resp.Body).Decode(v)
}
