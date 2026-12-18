// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package bridge lets external-dns and cert-manager write DNS through ADI drivers.
package bridge

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/miekg/dns"
	"google.golang.org/protobuf/types/known/structpb"
	"gopkg.in/yaml.v3"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
)

// Files is the folder the bridge reads its configuration from:
//
//	bridge.yaml                 the providers
//	writers/<provider>/<key>    a file per credential of the provider's driver
//	tsig/<provider>             the TSIG secret, in base64, of the key named after the provider
type Files string

// ProviderConfig is one provider in bridge.yaml.
type ProviderConfig struct {
	// Driver is the <driver> of autark8s-dns-<driver>, which serves the provider on its socket.
	Driver string `yaml:"driver"`
	// Settings go to the driver as they are.
	Settings map[string]any `yaml:"settings"`
	// Zones are the only zones the bridge writes through this provider.
	Zones []string `yaml:"zones"`

	settings *structpb.Struct
}

// One label of a DNS name, since it is a TSIG key's name.
var providerName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Providers reads and checks bridge.yaml.
func (f Files) Providers() (map[string]*ProviderConfig, error) {
	path := filepath.Join(string(f), "bridge.yaml")
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var config struct {
		Providers map[string]*ProviderConfig `yaml:"providers"`
	}
	decoder := yaml.NewDecoder(bytes.NewReader(text))
	decoder.KnownFields(true)
	if err := decoder.Decode(&config); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(config.Providers) == 0 {
		return nil, fmt.Errorf("%s names no provider", path)
	}
	for name, provider := range config.Providers {
		if err := provider.check(name); err != nil {
			return nil, fmt.Errorf("%s: provider %s: %w", path, name, err)
		}
	}
	return config.Providers, nil
}

func (c *ProviderConfig) check(name string) error {
	switch {
	case !providerName.MatchString(name):
		return fmt.Errorf("its name is not lower case letters, digits and dashes")
	case c == nil || c.Driver == "":
		return fmt.Errorf("it has no driver")
	case len(c.Zones) == 0:
		return fmt.Errorf("it has no zones")
	}
	for i, zone := range c.Zones {
		if c.Zones[i] = canonicalName(zone); c.Zones[i] == "" {
			return fmt.Errorf("a zone is empty")
		}
	}
	var err error
	if c.settings, err = structpb.NewStruct(c.Settings); err != nil {
		return fmt.Errorf("its settings: %w", err)
	}
	return nil
}

// account is the provider as a driver takes it, with the credentials the files hold now.
func (f Files) account(name string, settings *structpb.Struct) (*adiv1.Provider, error) {
	folder := filepath.Join(string(f), "writers", name)
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}
	credentials := map[string]string{}
	for _, entry := range entries {
		// Kubernetes keeps a Secret volume's versions in folders named ..*.
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		value, err := os.ReadFile(filepath.Join(folder, entry.Name()))
		if err != nil {
			return nil, err
		}
		credentials[entry.Name()] = string(value)
	}
	return &adiv1.Provider{Settings: settings, Credentials: credentials}, nil
}

func (f Files) tsigSecret(provider string) (string, error) {
	text, err := os.ReadFile(filepath.Join(string(f), "tsig", provider))
	return strings.TrimSpace(string(text)), err
}

func canonicalName(name string) string { return strings.ToLower(strings.TrimSuffix(name, ".")) }

// inZone compares labels. A name with an escaped character is in no zone, as ADI has none.
func inZone(name, zone string) bool {
	return !strings.Contains(name, `\`) && dns.IsSubDomain(dns.Fqdn(zone), dns.Fqdn(name))
}
