// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// StatedWriter is what a cluster has of its writer at a DNS provider.
type StatedWriter struct {
	// Identity is dns.writers.<provider>, which sync grants the cluster's zones to; empty when none is stated.
	Identity string
	// File is the path of the writer's credentials relative to the project's root, and HasFile whether it is there.
	File    string
	HasFile bool
}

// Writer is what SetWriter gives a cluster's writer; what is empty stays as it is.
type Writer struct {
	Identity    string
	Credentials map[string]string
}

// WriterChange is a writer before and after a change. The credentials are never in it.
type WriterChange struct {
	Was, Is StatedWriter
	// Credentials says that the file gets new ones.
	Credentials bool
}

// WrittenProviders are the DNS providers of the zones the cluster writes, sorted.
func (c *Cluster) WrittenProviders() ([]string, error) {
	settings, err := c.project.Settings()
	if err != nil {
		return nil, err
	}
	dns, err := settings.DNS()
	if err != nil {
		return nil, err
	}
	stated, err := c.Read("dns")
	return dns.WrittenProviders(stated.DNS.AppZones), err
}

// AddAppZone puts the zone after those of dns.app_zones, unless it is there, and says whether it did.
func (c *Cluster) AddAppZone(name string) (bool, error) {
	stated, err := c.Read("dns")
	if err != nil || slices.Contains(stated.DNS.AppZones, name) {
		return false, err
	}
	return true, c.edit(func(root *yamledit.Node) { root.Append(name, "dns", "app_zones") }, "dns")
}

// ClustersNaming are the other clusters that name the zone in dns.app_zones; one whose file can't be read is left out.
func (c *Cluster) ClustersNaming(zone string) ([]string, error) {
	names, err := c.project.Clusters()
	if err != nil {
		return nil, err
	}
	var naming []string
	for _, name := range names {
		if name == c.name {
			continue
		}
		other, err := c.project.Cluster(name)
		if err != nil {
			continue
		}
		if stated, err := other.Read("dns"); err == nil && slices.Contains(stated.DNS.AppZones, zone) {
			naming = append(naming, name)
		}
	}
	return naming, nil
}

// Writer is what the cluster has of its writer at the provider. It refuses a provider that the project lacks, and one the cluster
// writes no zone at.
func (c *Cluster) Writer(provider string) (StatedWriter, error) {
	settings, err := c.project.Settings()
	if err != nil {
		return StatedWriter{}, err
	}
	if err := settings.hasProvider("the writer's provider", provider); err != nil {
		return StatedWriter{}, err
	}
	written, err := c.WrittenProviders()
	if err != nil {
		return StatedWriter{}, err
	}
	if !slices.Contains(written, provider) {
		return StatedWriter{}, fmt.Errorf("%s writes no zone at %s, so it needs no writer there: give it a zone first with `autark8s cluster dns add %s <zone>`", c.name, provider, c.name)
	}
	stated, err := c.Read("dns")
	if err != nil {
		return StatedWriter{}, err
	}
	w := StatedWriter{Identity: stated.DNS.Writers[provider], File: project.DNSWriterPath(c.name, provider)}
	_, err = c.files.Text(filepath.Join(c.project.root, w.File))
	w.HasFile = err == nil
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return w, err
}

// SetWriter states the writer's identity, plans a new file of its credentials in place of any other, or both. The credentials are
// encrypted here, and only their encrypted text is held.
func (c *Cluster) SetWriter(ctx context.Context, env tool.Env, provider string, w Writer) (WriterChange, error) {
	was, err := c.Writer(provider)
	if err != nil {
		return WriterChange{}, err
	}
	if w.Identity != "" && w.Identity != was.Identity {
		if err := c.edit(func(root *yamledit.Node) { root.Set(w.Identity, "dns", "writers", provider) }, "dns"); err != nil {
			return WriterChange{}, err
		}
	}
	if len(w.Credentials) > 0 {
		sealed, err := sealWriter(ctx, env, was.File, provider, w.Credentials)
		if err != nil {
			return WriterChange{}, err
		}
		c.files.Put(filepath.Join(c.project.root, was.File), sealed)
	}
	is, err := c.Writer(provider)
	return WriterChange{Was: was, Is: is, Credentials: len(w.Credentials) > 0}, err
}

// sealWriter is the Secret of the credentials, encrypted by the project's rule for its path.
func sealWriter(ctx context.Context, env tool.Env, rel, provider string, credentials map[string]string) ([]byte, error) {
	var fields []secrets.Field
	for _, name := range slices.Sorted(maps.Keys(credentials)) {
		fields = append(fields, secrets.Field{Key: []string{"stringData", name}, Value: credentials[name]})
	}
	return secrets.Sealed(ctx, env, rel, struct {
		APIVersion string            `yaml:"apiVersion"`
		Kind       string            `yaml:"kind"`
		Metadata   map[string]string `yaml:"metadata"`
		Type       string            `yaml:"type"`
		StringData map[string]string `yaml:"stringData"`
	}{"v1", "Secret", map[string]string{"name": project.DNSWriterSecret(provider), "namespace": project.DNSNamespace}, "Opaque", credentials}, fields...)
}
