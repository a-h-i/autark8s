// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"text/template"

	"gopkg.in/yaml.v3"
)

//go:embed cluster.yaml.tmpl
var clusterStarter string

var clusterTemplate = template.Must(template.New("cluster").Parse(clusterStarter))

var versionPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

var hostnamePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// The versions a new cluster starts on.
const (
	DefaultTalosVersion      = "v1.14.7"
	DefaultKubernetesVersion = "v1.37.3"
)

// maxClusterID is the highest ID the cluster schema allows.
const maxClusterID = 127

// Cluster is what a cluster's starter topology file is written from.
type Cluster struct {
	Name              string
	ID                int // 0 takes the lowest ID no cluster has.
	Data              string
	TalosVersion      string
	KubernetesVersion string
	APIHostname       string
	Hosts             []string
	StoragePool       string
}

func (c Cluster) validate() error {
	switch {
	case !namePattern.MatchString(c.Name):
		return fmt.Errorf("name %q: lower-case letters, digits and dashes, starting with a letter", c.Name)
	case c.ID < 0 || c.ID > maxClusterID:
		return fmt.Errorf("id %d: must be 1 to %d", c.ID, maxClusterID)
	case c.Data != "internal" && c.Data != "customer":
		return fmt.Errorf("data %q: must be internal or customer", c.Data)
	case !versionPattern.MatchString(c.TalosVersion):
		return fmt.Errorf("Talos version %q: must look like v1.2.3", c.TalosVersion)
	case !versionPattern.MatchString(c.KubernetesVersion):
		return fmt.Errorf("Kubernetes version %q: must look like v1.2.3", c.KubernetesVersion)
	case !hostnamePattern.MatchString(c.APIHostname):
		return fmt.Errorf("API host name %q is not a host name", c.APIHostname)
	case len(c.Hosts) == 0:
		return errors.New("a cluster needs at least one host")
	case c.StoragePool == "":
		return errors.New("storage pool is empty")
	}
	for i, h := range c.Hosts {
		if !namePattern.MatchString(h) {
			return fmt.Errorf("host %q is not a host's name", h)
		}
		if slices.Contains(c.Hosts[:i], h) {
			return fmt.Errorf("host %s is named twice", h)
		}
	}
	return nil
}

// AddClusterTopology writes the cluster's starter topology file into the project at root: one
// control plane node on the first host. It never overwrites a file.
func AddClusterTopology(root string, c Cluster) (string, error) {
	if err := c.validate(); err != nil {
		return "", err
	}
	for _, h := range c.Hosts {
		groups, err := volumeGroups(root, h)
		if err != nil {
			return "", err
		}
		if h == c.Hosts[0] && !slices.Contains(groups, c.StoragePool) {
			return "", fmt.Errorf("host %s has no volume group %s (it has: %s)", h, c.StoragePool, orNone(groups))
		}
	}
	used, err := clusterIDs(root)
	if err != nil {
		return "", err
	}
	if c.ID == 0 {
		if c.ID = lowestFree(used); c.ID == 0 {
			return "", fmt.Errorf("every cluster ID up to %d is taken", maxClusterID)
		}
	} else if other, taken := used[c.ID]; taken {
		return "", fmt.Errorf("id %d is cluster %s's", c.ID, other)
	}
	var out bytes.Buffer
	if err := clusterTemplate.Execute(&out, c); err != nil {
		return "", err
	}
	path := filepath.Join(root, "topology", "clusters", c.Name+".yaml")
	return path, writeNew(path, out.Bytes())
}

// volumeGroups returns the names of the volume groups in a host's topology file.
func volumeGroups(root, host string) ([]string, error) {
	path := filepath.Join(root, "topology", "hosts", host+".yaml")
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("the project has no host %s (%s)", host, path)
	}
	if err != nil {
		return nil, err
	}
	var file struct {
		Storage struct {
			VolumeGroups map[string]yaml.Node `yaml:"volume_groups"`
		} `yaml:"storage"`
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	names := make([]string, 0, len(file.Storage.VolumeGroups))
	for name := range file.Storage.VolumeGroups {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

// clusterIDs returns which cluster holds each ID in the project.
func clusterIDs(root string) (map[int]string, error) {
	paths, err := filepath.Glob(filepath.Join(root, "topology", "clusters", "*.yaml"))
	if err != nil {
		return nil, err
	}
	used := map[int]string{}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var file struct {
			Name string `yaml:"name"`
			ID   int    `yaml:"id"`
		}
		if err := yaml.Unmarshal(raw, &file); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		used[file.ID] = file.Name
	}
	return used, nil
}

func lowestFree(used map[int]string) int {
	for id := 1; id <= maxClusterID; id++ {
		if _, taken := used[id]; !taken {
			return id
		}
	}
	return 0
}

func orNone(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}
