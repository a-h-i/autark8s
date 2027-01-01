// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"fmt"
	"maps"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/project"
)

// ProviderChange is a DNS provider before and after a change.
type ProviderChange struct {
	Was, Is project.DNSProvider
	// Replaced says the project had the provider.
	Replaced bool
	// Users are the clusters that write zones at it.
	Users []ProviderUser
}

// ProviderUser is what a cluster that writes zones at a provider states of its DNS.
type ProviderUser struct {
	Cluster  string
	AppZones []string
	Writer   StatedWriter
}

// SetProvider states a DNS provider, or replaces it whole. It refuses a credentials file that another provider uses.
func (s *Settings) SetProvider(name string, p project.DNSProvider) (ProviderChange, error) {
	change := ProviderChange{Is: p}
	before, err := s.DNS()
	if err != nil {
		return change, err
	}
	for _, other := range slices.Sorted(maps.Keys(before.Providers)) {
		if other != name && before.Providers[other].Credentials == p.Credentials {
			return change, fmt.Errorf("%s: dns.providers.%s has its credentials in %s: take another name, or move that file and state its new path there", project.File, other, p.Credentials)
		}
	}
	change.Was, change.Replaced = before.Providers[name]
	s.set("dns", struct {
		Driver      string         `yaml:"driver"`
		Settings    map[string]any `yaml:"settings,omitempty"`
		Credentials string         `yaml:"credentials"`
		Image       string         `yaml:"image,omitempty"`
	}{p.Driver, p.Settings, p.Credentials, p.Image}, "providers", name)
	after, err := s.DNS()
	if err != nil {
		return change, err
	}
	change.Users, err = s.project.providerUsers(after, name)
	return change, err
}

// providerUsers are the clusters that write zones at the provider.
func (p *Project) providerUsers(dns project.DNS, provider string) ([]ProviderUser, error) {
	names, err := p.Clusters()
	if err != nil {
		return nil, err
	}
	var users []ProviderUser
	for _, name := range names {
		c, err := p.clusterUse(dns, name)
		if err != nil {
			return nil, err
		}
		for _, w := range c.Writers {
			if w.Provider == provider && len(w.Zones) > 0 {
				users = append(users, ProviderUser{Cluster: name, AppZones: c.AppZones, Writer: w.StatedWriter})
			}
		}
	}
	return users, nil
}
