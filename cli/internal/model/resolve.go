// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/trustroots"
)

// Resolved is a cluster with all it refers to, judged, as its files and the project file are to be with the changes that are not
// saved yet. It is read, never changed.
type Resolved struct {
	Cluster topology.Cluster
	// Hosts are the hosts the cluster lists, by name.
	Hosts map[string]topology.Host
	// Blocks are the public addresses the cluster may hand out, from its vSwitch.
	Blocks []topology.AddressBlock
	// Clusters are all clusters of the project, sorted by name; of the others only the name, the ID and the telemetry are given.
	Clusters []topology.Cluster
	Settings UsedSettings
	// SnapshotKeys are who can open the cluster's scheduled etcd snapshots; none without etcd.backups.
	SnapshotKeys SnapshotKeys

	root  string
	files *Files
}

// UsedSettings is what the project file states for its clusters.
type UsedSettings struct {
	Ingest       project.Ingest
	DNS          project.DNS
	Certificates project.Certificates
	Repo         project.Repo
	// TrustRoots are the certificates trust.roots lists, as PEM; nil when the project lists none.
	TrustRoots []byte
	// ClusterRetention and HostRetention are how long the telemetry of the clusters and of the hosts is kept.
	ClusterRetention, HostRetention topology.Retention
}

// Root is the project's folder.
func (r *Resolved) Root() string { return r.root }

// Files are those of the cluster, as Cluster.Files has them; every topology file that was read is held there too.
func (r *Resolved) Files() *Files { return r.files }

// Resolve follows what the cluster refers to. It refuses what the schemas refuse in the cluster's own file, the files of its hosts and
// that of its vSwitch, a fault in what it gives of them, and one in the settings; a listed host without a file; a VM on a host that is not listed; and an ID that
// another cluster has. Of every other cluster it judges the name, the ID and the telemetry, and of every other vSwitch the clusters.
func (c *Cluster) Resolve() (*Resolved, error) {
	settings, err := c.project.Settings()
	if err != nil {
		return nil, err
	}
	r := &Resolved{root: c.project.root, files: c.files, Hosts: map[string]topology.Host{}}
	if r.Settings, err = settings.forClusters(c.files.Text); err != nil {
		return nil, err
	}
	if len(settings.changed) == 0 {
		c.files.hold(settings.path, settings.raw)
	}
	if r.Cluster, err = topology.WholeCluster(c.rel, c.Topology()); err != nil {
		return nil, err
	}
	c.project.judged(c.rel)
	if r.SnapshotKeys, err = settings.snapshotKeys(c.rel, r.Cluster.EtcdBackups); err != nil {
		return nil, err
	}
	if err := topology.CheckPlaced(c.rel, r.Cluster); err != nil {
		return nil, err
	}
	if r.Clusters, err = c.withOthers(r.Cluster); err != nil {
		return nil, err
	}
	if err := topology.CheckOwnID(c.rel, r.Cluster, r.Clusters); err != nil {
		return nil, err
	}
	for _, name := range r.Cluster.Hosts {
		if r.Hosts[name], err = c.host(name); err != nil {
			return nil, err
		}
	}
	r.Blocks, err = c.addressBlocks()
	return r, err
}

// forClusters is what the settings state for the project's clusters, with the content of the files they name taken from read.
func (s *Settings) forClusters(read topology.Reader) (used UsedSettings, err error) {
	var roots any
	if err := s.root.Get("trust", "roots").Decode(&roots); err != nil {
		return used, err
	}
	if used.TrustRoots, err = trustroots.Bundle(read, s.project.root, "trust.roots", roots); err != nil {
		return used, err
	}
	if used.DNS, err = project.ParseDNS(s.root); err != nil {
		return used, err
	}
	if used.Certificates, err = project.ParseCertificates(read, s.project.root, s.root); err != nil {
		return used, err
	}
	if used.Ingest, err = s.Ingest("certificates", "dns", "repo", "trust"); err != nil {
		return used, err
	}
	if used.Repo, err = project.ParseRepo(s.root); err != nil {
		return used, err
	}
	used.ClusterRetention, used.HostRetention, err = project.ParseRetention(s.root)
	return used, err
}

// withOthers is the cluster, as it is given, among all clusters of the project.
func (c *Cluster) withOthers(own topology.Cluster) ([]topology.Cluster, error) {
	all, err := c.others()
	if err != nil {
		return nil, err
	}
	all = append(all, own)
	slices.SortFunc(all, func(a, b topology.Cluster) int { return strings.Compare(a.Name, b.Name) })
	return all, nil
}

// others are the project's other clusters, with the ID and the telemetry of each.
func (c *Cluster) others() ([]topology.Cluster, error) {
	names, err := c.project.Clusters()
	if err != nil {
		return nil, err
	}
	var others []topology.Cluster
	for _, name := range names {
		if name == c.name {
			continue
		}
		raw, err := topology.ReadClusterText(c.files.Text, c.project.root, name)
		if err != nil {
			return nil, err
		}
		rel := filepath.ToSlash(topology.ClusterFile("", name))
		other, err := topology.ClusterParts(rel, raw, "id", "telemetry")
		if err != nil {
			return nil, err
		}
		_, fault := topology.WholeCluster(rel, raw)
		c.project.unused(rel, fault)
		others = append(others, other)
	}
	return others, nil
}

// host is the host of that name, once its file is judged against its schema.
func (c *Cluster) host(name string) (topology.Host, error) {
	h, err := c.project.Host(name)
	if err != nil {
		return topology.Host{}, err
	}
	c.files.hold(h.path, h.was)
	if _, err := topology.Validate(h.rel, h.now); err != nil {
		return topology.Host{}, err
	}
	return h.Read("region", "address", "cpus", "storage", "hardware")
}

// addressBlocks are the cluster's in the vSwitch it is on, whose whole file is judged.
func (c *Cluster) addressBlocks() ([]topology.AddressBlock, error) {
	names, err := topology.VSwitchNames(c.project.root)
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		raw, err := c.files.Text(topology.VSwitchFile(c.project.root, name))
		if err != nil {
			return nil, err
		}
		if err := topology.CheckClustersListed(filepath.ToSlash(topology.VSwitchFile("", name)), raw); err != nil {
			return nil, err
		}
	}
	switches, err := topology.VSwitchClusters(c.files.Text, c.project.root)
	if err != nil {
		return nil, err
	}
	for _, v := range switches {
		rel := filepath.ToSlash(topology.VSwitchFile("", v.Name))
		raw, err := c.files.Text(v.Path)
		if err != nil {
			return nil, err
		}
		_, fault := topology.Validate(rel, raw)
		if fault == nil {
			fault = topology.CheckParts(rel, raw, "provider_id", "vlan", "subnets", "clusters")
		}
		if fault == nil {
			fault = topology.CheckVSwitchFile(rel, raw)
		}
		if fault != nil && v.Clusters[c.name] {
			return nil, fault
		}
		c.project.unused(rel, fault)
	}
	return topology.AddressBlocks(switches, c.name)
}
