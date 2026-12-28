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

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

const (
	hostsSecrets  = "ansible/inventory/group_vars/hosts.sops.yaml"
	hostsPassword = "alloy_ingest_password"
)

// MissingHostsPassword says how to make the password the hosts send their telemetry with. It is empty when the project has the
// password, or states no ingest.
func MissingHostsPassword(root string) (string, error) {
	section, err := readObservability(root)
	if err != nil {
		return "", err
	}
	ingest, err := ParseIngest(section)
	if err != nil {
		return "", fmt.Errorf("%s: %w", File, err)
	}
	if !ingest.Stated() && yamledit.Key(yamledit.Deref(section), "base_remote_url") == nil {
		return "", nil
	}
	fill := "`sops edit " + hostsSecrets + "`, to a random value such as `openssl rand -hex 32` prints"
	raw, err := os.ReadFile(filepath.Join(root, hostsSecrets))
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Sprintf("make the password the hosts send with, once for all of them: `autark8s secret new %s %s`, then set it with %s", hostsSecrets, hostsPassword, fill), nil
	}
	if err != nil {
		return "", err
	}
	var secrets map[string]any
	if err := yaml.Unmarshal(raw, &secrets); err != nil {
		return "", fmt.Errorf("%s: not a mapping of secrets", hostsSecrets)
	}
	// sops leaves an empty value as it is, and encrypts any other.
	if value := secrets[hostsPassword]; value == nil || value == "" {
		return fmt.Sprintf("set %s, the password all hosts send with, in %s: %s", hostsPassword, hostsSecrets, fill), nil
	}
	return "", nil
}
