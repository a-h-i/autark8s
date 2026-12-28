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
	// ProviderID is as the file writes it, or nil when it has none.
	ProviderID *string `yaml:"provider_id"`
}

// identitySchema takes each rule from the host schema.
const identitySchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "required": ["name", "region", "address"],
  "properties": {
    "name": { "$ref": "host.schema.json#/properties/name" },
    "region": { "$ref": "host.schema.json#/properties/region" },
    "address": { "$ref": "host.schema.json#/properties/address" },
    "provider_id": { "$ref": "host.schema.json#/properties/provider_id" }
  }
}`

var hostIdentity = compiled("host", identitySchema)

// ParseHostIdentity reads the identity in the host's topology file; Validate checks the rest of the file.
func ParseHostIdentity(host string, raw []byte) (HostIdentity, error) {
	path := filepath.ToSlash(HostFile("", host))
	if _, err := validate(path, raw, hostIdentity); err != nil {
		return HostIdentity{}, err
	}
	var h HostIdentity
	if err := yaml.Unmarshal(raw, &h); err != nil {
		return HostIdentity{}, err
	}
	return h, nil
}
