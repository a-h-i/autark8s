package main

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// The topology files belong to the platform's OpenTofu modules: each struct reads a few keys and Other takes the rest.
type hostFile struct {
	Name  string         `yaml:"name"`
	Other map[string]any `yaml:",inline"`
}

type nodeFile struct {
	Host  string         `yaml:"host"`
	Other map[string]any `yaml:",inline"`
}

type poolFile struct {
	Nodes ordered[nodeFile] `yaml:"nodes"`
	Other map[string]any    `yaml:",inline"`
}

type clusterFile struct {
	Name      string            `yaml:"name"`
	ID        int               `yaml:"id"`
	NodePools ordered[poolFile] `yaml:"node_pools"`
	Other     map[string]any    `yaml:",inline"`
}

// Node is a VM of a cluster: its name as the topology has it, and the host it runs on.
type Node struct {
	Name string
	Host string
}

// Cluster is a cluster of the topology, with its nodes in file order.
type Cluster struct {
	Name  string
	ID    int
	Nodes []Node
}

// Topology is the hosts, by file name, and the clusters, by id.
type Topology struct {
	Hosts    []string
	Clusters []Cluster
}

// label is the node's name without its cluster's prefix.
func (c Cluster) label(n Node) string {
	return strings.TrimPrefix(n.Name, c.Name+"-")
}

func yamlFiles(dir string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	if len(files) == 0 {
		return nil, fmt.Errorf("%s: no .yaml files", dir)
	}
	return files, nil
}

// loadTopology reads the hosts and clusters under dir.
func loadTopology(dir string) (Topology, error) {
	var t Topology
	files, err := yamlFiles(filepath.Join(dir, "hosts"))
	if err != nil {
		return t, err
	}
	known := map[string]bool{}
	for _, f := range files {
		var h hostFile
		if err := readYAML(f, &h); err != nil {
			return t, err
		}
		if h.Name == "" {
			return t, fmt.Errorf("%s: no name", f)
		}
		t.Hosts = append(t.Hosts, h.Name)
		known[h.Name] = true
	}
	files, err = yamlFiles(filepath.Join(dir, "clusters"))
	if err != nil {
		return t, err
	}
	for _, f := range files {
		var cf clusterFile
		if err := readYAML(f, &cf); err != nil {
			return t, err
		}
		c := Cluster{Name: cf.Name, ID: cf.ID}
		for _, pool := range cf.NodePools {
			for _, n := range pool.Val.Nodes {
				if !known[n.Val.Host] {
					return t, fmt.Errorf("%s: node %s is on host %q, which has no file", f, n.Key, n.Val.Host)
				}
				c.Nodes = append(c.Nodes, Node{Name: n.Key, Host: n.Val.Host})
			}
		}
		t.Clusters = append(t.Clusters, c)
	}
	sort.SliceStable(t.Clusters, func(i, j int) bool { return t.Clusters[i].ID < t.Clusters[j].ID })
	return t, nil
}
