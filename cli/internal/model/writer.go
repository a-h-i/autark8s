// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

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
	// Listed says that the controllers' kustomization lists the file, so that Flux applies it.
	Listed bool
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

// RemoveWriter takes out the writer's identity and its file, whether or not the cluster writes a zone at the provider, and gives what
// it had. The file's line in the controllers' kustomization stays for a sync to take out. It refuses a provider that the project lacks
// and the cluster has nothing of.
func (c *Cluster) RemoveWriter(provider string) (StatedWriter, error) {
	was, err := c.writer(provider)
	if err != nil {
		return was, err
	}
	if was.Nothing() {
		settings, err := c.project.Settings()
		if err != nil {
			return was, err
		}
		return was, settings.hasProvider("the writer's provider", provider)
	}
	if was.Identity != "" {
		if err := c.removeIdentity(provider); err != nil {
			return was, err
		}
	}
	if was.HasFile {
		c.files.Remove(filepath.Join(c.project.root, was.File))
	}
	return was, nil
}

// Nothing says that the cluster has no credentials and no identity of the writer.
func (w StatedWriter) Nothing() bool { return !w.HasFile && w.Identity == "" }

// writer is what the cluster has of its writer at the provider.
func (c *Cluster) writer(provider string) (StatedWriter, error) {
	stated, err := c.Read("dns")
	if err != nil {
		return StatedWriter{}, err
	}
	w := StatedWriter{Identity: stated.DNS.Writers[provider], File: project.DNSWriterPath(c.name, provider)}
	_, err = c.files.Text(filepath.Join(c.project.root, w.File))
	w.HasFile = err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return w, err
	}
	w.Listed, err = c.listsWriter(provider)
	return w, err
}

// listsWriter says whether the controllers' kustomization lists the writer's file.
func (c *Cluster) listsWriter(provider string) (bool, error) {
	file := filepath.Join(c.project.root, project.OwnControllers(c.name))
	raw, err := c.files.Text(file)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	values, err := kustomization.ValuesText(file, raw, "resources")
	name := fmt.Sprintf(project.DNSWriterFile, provider)
	return slices.ContainsFunc(values, func(v string) bool { return path.Clean(v) == name }), err
}

// writerFiles are the providers that the cluster has a writer's file for on disk, also one the project doesn't state.
func (c *Cluster) writerFiles() ([]string, error) {
	files, err := fs.Glob(os.DirFS(c.project.root), project.DNSWriterPath(c.name, "*"))
	for i, file := range files {
		files[i] = strings.TrimSuffix(strings.TrimPrefix(path.Base(file), "dns-"), ".sops.yaml")
	}
	return files, err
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
