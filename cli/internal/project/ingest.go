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
	if s.Observability.BaseRemoteURL != "" {
		return OptionalIngestURL(s.Observability.BaseRemoteURL, "")
	}
	d, err := ReadDNS(root)
	if err != nil {
		return "", err
	}
	if d.Infra.Zone == "" {
		return "", fmt.Errorf("set observability.base_remote_url or dns.infra.zone in %s", File)
	}
	return OptionalIngestURL("", d.Infra.Zone)
}

// OptionalIngestURL returns an empty URL for hosts without an ingest destination.
func OptionalIngestURL(url, zone string) (string, error) {
	if url != "" {
		if !ingestURL.MatchString(url) {
			return "", fmt.Errorf("observability.base_remote_url in %s must be https://<host>[/<path>], with no port, query or trailing slash", File)
		}
		return url, nil
	}
	if zone == "" {
		return "", nil
	}
	return "https://observability." + zone, nil
}
