// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// HostIdentity is what a host's topology file says about which server the host is.
type HostIdentity struct {
	Name    string `yaml:"name"`
	Region  string `yaml:"region"`
	Address string `yaml:"address"`
	// ProviderID keeps the value's tag and spelling, and is zero when the file has none.
	ProviderID yaml.Node `yaml:"provider_id"`
}

var hostIdentity = schema("host", "name", "region", "address", "provider_id")

// ParseHostIdentity reads the identity in the host's topology file; Validate checks the rest of the file.
func ParseHostIdentity(host string, raw []byte) (HostIdentity, error) {
	path := filepath.ToSlash(HostFile("", host))
	if _, err := validate(path, raw, hostIdentity); err != nil {
		return HostIdentity{}, NameAlone(err)
	}
	var h HostIdentity
	if err := yaml.Unmarshal(raw, &h); err != nil {
		return HostIdentity{}, err
	}
	return h, nil
}
