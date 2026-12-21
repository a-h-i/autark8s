// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"fmt"
	"regexp"
)

var ingestURL = regexp.MustCompile(`^https://[A-Za-z0-9.-]+(/[A-Za-z0-9._~-]+)*$`)

// IngestURL is the base URL the project's clusters send their telemetry to: observability.base_remote_url of autark8s.yaml,
// else https://observability.<dns.infra.zone>.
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
	d, err := ReadDNS(root)
	if err != nil {
		return "", err
	}
	if d.Infra.Zone == "" {
		return "", fmt.Errorf("set observability.base_remote_url or dns.infra.zone in %s", File)
	}
	return "https://observability." + d.Infra.Zone, nil
}
