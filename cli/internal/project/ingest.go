// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"gopkg.in/yaml.v3"
)

var ingestURL = regexp.MustCompile(`^https://[A-Za-z0-9.-]+(/[A-Za-z0-9._~-]+)*$`)

// IngestURL is the base URL the project's clusters send their telemetry to: observability.base_remote_url of autark8s.yaml,
// else https://observability.<DNS_DOMAIN>.
func IngestURL(root string) (string, error) {
	s, err := ReadSettings(root)
	if err != nil {
		return "", err
	}
	if url := s.Observability.BaseRemoteURL; url != "" {
		if !ingestURL.MatchString(url) {
			return "", fmt.Errorf("observability.base_remote_url in %s: %s isn't https://<host>[/<path>], with no port, query or trailing slash", File, url)
		}
		return url, nil
	}
	const dnsVars = "kubernetes/settings/dns-vars.yaml"
	raw, err := os.ReadFile(filepath.Join(root, dnsVars))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	var vars struct {
		Data struct {
			Domain string `yaml:"DNS_DOMAIN"`
		} `yaml:"data"`
	}
	if err := yaml.Unmarshal(raw, &vars); err != nil {
		return "", fmt.Errorf("%s: %w", dnsVars, err)
	}
	if vars.Data.Domain == "" {
		return "", fmt.Errorf("set observability.base_remote_url in %s, or DNS_DOMAIN in %s", File, dnsVars)
	}
	return "https://observability." + vars.Data.Domain, nil
}
