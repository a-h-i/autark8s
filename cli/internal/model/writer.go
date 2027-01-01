// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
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

// AppZoneRemoval is what taking a zone out of dns.app_zones did.
type AppZoneRemoval struct {
	// Removed is false when the cluster does not name the zone.
	Removed bool
	// Zone is what dns.zones states of it; its provider is empty when it states nothing.
	Zone project.DNSZone
	// Identity is the cluster's dns.writers entry for the zone's provider, if it had one.
	Identity string
	// LastAtProvider says the cluster writes no other zone at the zone's provider, so the identity is taken out too.
	LastAtProvider bool
}

// RemoveAppZone takes the zone out of dns.app_zones; the last zone at a provider takes its dns.writers entry along.
func (c *Cluster) RemoveAppZone(name string) (AppZoneRemoval, error) {
	var done AppZoneRemoval
	stated, err := c.Read("dns")
	if err != nil || !slices.Contains(stated.DNS.AppZones, name) {
		return done, err
	}
	settings, err := c.project.Settings()
	if err != nil {
		return done, err
	}
	dns, err := settings.DNS()
	if err != nil {
		return done, err
	}
	err = c.edit(func(root *yamledit.Node) {
		for _, item := range root.Get("dns", "app_zones").Items() {
			if listed, _ := item.Text(); listed == name {
				item.Remove()
			}
		}
	}, "dns")
	if err != nil {
		return done, err
	}
	done.Removed, done.Zone = true, dns.Zones[name]
	provider := done.Zone.Provider
	written, err := c.WrittenProviders()
	if err != nil || provider == "" {
		return done, err
	}
	done.Identity = stated.DNS.Writers[provider]
	done.LastAtProvider = !slices.Contains(written, provider)
	if done.LastAtProvider && done.Identity != "" {
		err = c.removeIdentity(provider)
	}
	return done, err
}

// removeIdentity takes the provider's entry out of dns.writers, and the map with its last one.
func (c *Cluster) removeIdentity(provider string) error {
	return c.edit(func(root *yamledit.Node) {
		root.Get("dns", "writers", provider).Remove()
		if len(root.Get("dns", "writers").Keys()) == 0 {
			root.Get("dns", "writers").Remove()
		}
	}, "dns")
}

// ZonesAt are the zones the cluster writes its names in at the provider: its app zones there, and its own zone name when the provider serves the domain.
func (c *Cluster) ZonesAt(provider string) ([]string, error) {
	settings, err := c.project.Settings()
	if err != nil {
		return nil, err
	}
	dns, err := settings.DNS()
	if err != nil {
		return nil, err
	}
	stated, err := c.Read("dns")
	if err != nil {
		return nil, err
	}
	var zones []string
	for _, name := range stated.DNS.AppZones {
		if zone, ok := dns.Zones[name]; ok && zone.Provider == provider {
			zones = append(zones, name)
		}
	}
	if dns.Infra.Zone != "" && dns.Infra.Provider == provider {
		zones = append(zones, c.name+"."+dns.Infra.Zone)
	}
	return zones, nil
}

// WriterRemoval is what a cluster had of its writer at a provider before it was taken out.
type WriterRemoval struct {
	Was StatedWriter
	// List is the path of the controllers' kustomization, relative to the project, when it listed the writer's file.
	List string
}

// Nothing says the cluster had nothing of the writer.
func (r WriterRemoval) Nothing() bool { return !r.Was.HasFile && r.Was.Identity == "" && r.List == "" }

// RemoveWriter takes out the writer's identity, its file and the file's line in the controllers' kustomization, whether or not
// the cluster writes a zone at the provider. It refuses a provider that the project lacks and the cluster has nothing of.
func (c *Cluster) RemoveWriter(provider string) (WriterRemoval, error) {
	var done WriterRemoval
	var err error
	if done.Was, err = c.writer(provider); err != nil {
		return done, err
	}
	list, err := c.unlistWriter(provider)
	if err != nil {
		return done, err
	}
	done.List = list
	if done.Nothing() {
		settings, err := c.project.Settings()
		if err != nil {
			return done, err
		}
		return done, settings.hasProvider("the writer's provider", provider)
	}
	if done.Was.Identity != "" {
		if err := c.removeIdentity(provider); err != nil {
			return done, err
		}
	}
	if done.Was.HasFile {
		c.files.Remove(filepath.Join(c.project.root, done.Was.File))
	}
	return done, nil
}

// unlistWriter takes the writer's file out of the controllers' kustomization, and gives that file's path when it was listed.
func (c *Cluster) unlistWriter(provider string) (string, error) {
	rel := path.Join("kubernetes", c.name, "controllers", "kustomization.yaml")
	file := filepath.Join(c.project.root, rel)
	raw, err := c.files.Text(file)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	entry := kustomization.Entry{List: "resources", Value: fmt.Sprintf(project.DNSWriterFile, provider)}
	left, err := kustomization.RemoveText(file, raw, entry)
	if err != nil || bytes.Equal(left, raw) {
		return "", err
	}
	c.files.Put(file, left)
	return rel, nil
}

// writer is what the cluster has of its writer at the provider.
func (c *Cluster) writer(provider string) (StatedWriter, error) {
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
	return c.writer(provider)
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
