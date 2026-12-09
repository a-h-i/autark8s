// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// releases.go lists the releases GitHub has; Run reads them to find the target and the versions between.

package update

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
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
	base := g.API
	if base == "" {
		base = "https://api.github.com"
	}
	var all []Release
	for page := 1; ; page++ {
		req, err := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/repos/%s/releases?per_page=100&page=%d", base, Repository, page), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		if token := os.Getenv("GITHUB_TOKEN"); token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("list the releases of %s: %w", Repository, err)
		}
		var batch []Release
		err = func() error {
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("list the releases of %s: GitHub answered %s", Repository, resp.Status)
			}
			return json.NewDecoder(resp.Body).Decode(&batch)
		}()
		if err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			return all, nil
		}
		all = append(all, batch...)
	}
}
