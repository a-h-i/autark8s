// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

//go:embed cluster.yaml.tmpl
var clusterStarter string

var clusterTemplate = template.Must(template.New("cluster").Funcs(template.FuncMap{"text": YAMLText}).Parse(clusterStarter))

var versionPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

var hostnamePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// The versions a new cluster starts on.
const (
	DefaultTalosVersion      = "v1.15.0"
	DefaultKubernetesVersion = "v1.37.4"
)

// maxClusterID is the highest ID the cluster schema allows.
const maxClusterID = 127

// DataClasses are the kinds of data a cluster may hold.
var DataClasses = []string{"internal", "customer"}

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
	Issuers           []string // sorted issuer names from autark8s.yaml, written when non-empty
}

// Check refuses what no cluster can be, without looking at the project.
func (c Cluster) Check() error {
	if err := topology.CheckName(topology.ClusterKind, c.Name); err != nil {
		return err
	}
	switch {
	case c.ID < 0 || c.ID > maxClusterID:
		return fmt.Errorf("id %d: must be 1 to %d", c.ID, maxClusterID)
	case !slices.Contains(DataClasses, c.Data):
		return fmt.Errorf("data %q: must be %s", c.Data, strings.Join(DataClasses, " or "))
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
		if err := topology.CheckName(topology.HostKind, h); err != nil {
			return err
		}
		if slices.Contains(c.Hosts[:i], h) {
			return fmt.Errorf("host %s is named twice", h)
		}
	}
	return nil
}

// Text is the cluster's starter topology file, one control plane node on the first host, which has these volume groups. Its ID is the
// lowest that is not taken when c.ID is 0; taken are the names of the other clusters by their IDs.
func (c Cluster) Text(volumeGroups []string, taken map[int]string) ([]byte, error) {
	if err := c.Check(); err != nil {
		return nil, err
	}
	if !slices.Contains(volumeGroups, c.StoragePool) {
		return nil, fmt.Errorf("host %s has no volume group %s (it has: %s)", c.Hosts[0], c.StoragePool, orNone(volumeGroups))
	}
	if c.ID == 0 {
		if c.ID = lowestFree(taken); c.ID == 0 {
			return nil, fmt.Errorf("every cluster ID up to %d is taken", maxClusterID)
		}
	} else if other, has := taken[c.ID]; has {
		return nil, fmt.Errorf("id %d is cluster %s's", c.ID, other)
	}
	var out bytes.Buffer
	if err := clusterTemplate.Execute(&out, c); err != nil {
		return nil, err
	}
	return out.Bytes(), checkSchema(topology.ClusterFile("", c.Name), out.Bytes())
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
