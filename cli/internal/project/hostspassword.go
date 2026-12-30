// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

const (
	// HostsUser is the user all hosts send their telemetry with, and their tenant.
	HostsUser = topology.HostsTenant
	// HostsSecrets is the file of the secrets all hosts share, relative to the project's root.
	HostsSecrets = "ansible/inventory/group_vars/hosts.sops.yaml"
	// HostsPasswordKey is the key of the hosts' password in HostsSecrets.
	HostsPasswordKey = "alloy_ingest_password"
)

// MissingHostsPassword says how to make the password the hosts send their telemetry with by hand, and which ingest it is for. It
// is empty when the project has the password, or its hosts send nowhere.
func MissingHostsPassword(root string) (string, Ingest, error) {
	settings, err := openSettings(root)
	if err != nil {
		return "", Ingest{}, err
	}
	dns, err := ParseDNS(settings)
	if err != nil {
		return "", Ingest{}, err
	}
	address, err := HostIngestAddress(settings, dns.Infra.Zone)
	if err != nil || address == "" {
		return "", Ingest{}, err
	}
	ingest, err := ParseIngest(settings)
	if err != nil {
		return "", Ingest{}, err
	}
	fill := "`sops edit " + HostsSecrets + "`, to a random value such as `openssl rand -hex 32` prints"
	raw, err := os.ReadFile(filepath.Join(root, HostsSecrets))
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Sprintf("make the password the hosts send with, once for all of them: `autark8s secret new %s %s`, then set it with %s", HostsSecrets, HostsPasswordKey, fill), ingest, nil
	}
	if err != nil {
		return "", Ingest{}, err
	}
	if lacks, err := LacksHostsPassword(raw); err != nil || !lacks {
		return "", Ingest{}, err
	}
	return fmt.Sprintf("set %s, the password all hosts send with, in %s: %s", HostsPasswordKey, HostsSecrets, fill), ingest, nil
}

// LacksHostsPassword says whether raw, the file at HostsSecrets, holds no password for the hosts, without decrypting it: sops leaves
// an empty value as it is, and encrypts any other.
func LacksHostsPassword(raw []byte) (bool, error) {
	var secrets map[string]any
	if err := yaml.Unmarshal(raw, &secrets); err != nil {
		return false, fmt.Errorf("%s: not a mapping of secrets", HostsSecrets)
	}
	value := secrets[HostsPasswordKey]
	return value == nil || value == "", nil
}
