// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package topology owns where a project's topology files and cluster entry files are, and what the commands read from them.
package topology

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// ClusterFile is the path of the cluster's topology file in the project at root.
func ClusterFile(root, cluster string) string {
	return filepath.Join(root, "topology", "clusters", cluster+".yaml")
}

// HostFile is the path of the host's topology file in the project at root.
func HostFile(root, host string) string {
	return filepath.Join(HostsDir(root), host+".yaml")
}

// NoHostFile is the error for a host the project has no file for; it names the file relative to the project.
func NoHostFile(host string) error {
	return fmt.Errorf("no host file for %s: %s", host, filepath.ToSlash(HostFile("", host)))
}

// VSwitchFile is the path of the vSwitch's topology file in the project at root.
func VSwitchFile(root, vswitch string) string {
	return filepath.Join(root, "topology", "vswitches", vswitch+".yaml")
}

// HostsDir is the folder of the host topology files in the project at root; an empty root gives the path relative to the project.
func HostsDir(root string) string { return filepath.Join(root, "topology", "hosts") }

// TofuDir is the cluster's OpenTofu root in the project at root; an empty root gives the path relative to the project.
func TofuDir(root, cluster string) string { return filepath.Join(root, "tofu", "clusters", cluster) }

// KubernetesDir is the cluster's folder under kubernetes/ in the project at root; an empty root gives the path relative to the project.
func KubernetesDir(root, cluster string) string { return filepath.Join(root, "kubernetes", cluster) }

// TalosDir is the cluster's folder under talos/ in the project at root; an empty root gives the path relative to the project.
func TalosDir(root, cluster string) string { return filepath.Join(root, "talos", cluster) }

// TofuCluster returns the cluster whose OpenTofu root is the folder at rel, relative to the project's root.
func TofuCluster(rel string) (string, bool) { return clusterIn(rel, TofuDir("", "")) }

// KubernetesCluster returns the cluster whose folder under kubernetes/ is the folder at rel, relative to the project's root.
func KubernetesCluster(rel string) (string, bool) { return clusterIn(rel, KubernetesDir("", "")) }

// clusterIn returns the name of the folder rel when it is directly in the folder parent.
func clusterIn(rel, parent string) (string, bool) {
	cluster, ok := strings.CutPrefix(filepath.ToSlash(rel), filepath.ToSlash(parent)+"/")
	return cluster, ok && cluster != "" && !strings.Contains(cluster, "/")
}

// EntryFile is the path of the cluster's Flux entry file under kubernetes/ in the project at root.
func EntryFile(root, cluster string) string {
	return filepath.Join(KubernetesDir(root, cluster), cluster+".autark8s.yaml")
}

// Entry is a cluster's Flux entry file.
type Entry struct {
	Cluster string
	Path    string // slash-separated, relative to the project's root
}

// EntryFiles lists the entry files under kubernetes/ in the project at root, by path; a file not named after its folder is not one.
func EntryFiles(root string) ([]Entry, error) {
	files, err := fs.Glob(os.DirFS(root), EntryFile("", "*"))
	if err != nil {
		return nil, err
	}
	var entries []Entry
	for _, f := range files {
		cluster := filepath.Base(filepath.Dir(f))
		if f != EntryFile("", cluster) {
			continue
		}
		entries = append(entries, Entry{Cluster: cluster, Path: f})
	}
	return entries, nil
}

// Cluster is what the commands read from a cluster's topology file.
type Cluster struct {
	Name        string
	ID          int
	APIHostname string
	// KubernetesVersion is as the file states it, such as v1.37.4.
	KubernetesVersion string
	Hosts             []string // every host the cluster may use, in file order
	Pools             []string // sorted
	Nodes             []Node   // sorted by name
	HasDataDisks      bool     // a node of the cluster has a data disk
	DNS               ClusterDNS
	EtcdBackups       *EtcdBackups // nil when the cluster takes no etcd snapshots on a schedule

	path         string
	telemetry    *yamledit.Node
	certificates *yamledit.Node
}

// ClusterDNS is the DNS a cluster's file states beside its resolvers.
type ClusterDNS struct {
	// AppZones are names of the project's dns.zones.
	AppZones []string `yaml:"app_zones"`
	// Writers are the principals, by provider, that the provider's driver grants the cluster's zones to.
	Writers map[string]string `yaml:"writers"`
}

// Node is one of a cluster's nodes.
type Node struct {
	Name         string
	Host         string
	ControlPlane bool
	IPLastOctet  int
	Tainted      bool // a taint keeps off, or evicts, a pod that does not tolerate it
	VCPUs        int  // 0 when the file gives no number
	// ExclusiveCPUs says the VM's cpu_pool is exclusive.
	ExclusiveCPUs bool
	StoragePool   string     // the system disk's
	DataDisks     []DataDisk // sorted by key
}

// DataDisk is a node's data disk: its key, and the host's volume group it is in, or images.
type DataDisk struct {
	Key, Pool string
}

// NodeCIDR is the cluster's node network.
func (c Cluster) NodeCIDR() string { return fmt.Sprintf("10.32.%d.0/24", c.ID) }

// Address is the node's address in the cluster's node network.
func (c Cluster) Address(n Node) string { return fmt.Sprintf("10.32.%d.%d", c.ID, n.IPLastOctet) }

// FirstControlPlane is the first control plane by name.
func (c Cluster) FirstControlPlane() (Node, error) {
	for _, n := range c.Nodes {
		if n.ControlPlane {
			return n, nil
		}
	}
	return Node{}, fmt.Errorf("the cluster %s has no control plane node", c.Name)
}

// ReadCluster reads the topology file of the cluster in the project at root.
func ReadCluster(root, cluster string) (Cluster, error) {
	return ReadClusterFrom(os.ReadFile, root, cluster)
}

// ReadClusterFrom is ReadCluster with the file's content taken from read.
func ReadClusterFrom(read Reader, root, cluster string) (Cluster, error) {
	raw, err := ReadClusterText(read, root, cluster)
	if err != nil {
		return Cluster{}, err
	}
	return ParseCluster(ClusterFile(root, cluster), raw)
}

// ReadClusterText takes the text of the cluster's topology file from read, and refuses a wrong name.
func ReadClusterText(read Reader, root, cluster string) ([]byte, error) {
	raw, err := readNamed(read, root, ClusterKind, cluster)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("the project has no cluster %s (%s)", cluster, ClusterFile(root, cluster))
	}
	return raw, err
}

// ParseCluster reads a cluster's topology file from raw, the content of the file at path, and refuses a wrong name.
func ParseCluster(path string, raw []byte) (Cluster, error) {
	if err := CheckFile(ClusterKind, strings.TrimSuffix(filepath.Base(path), ".yaml"), raw); err != nil {
		return Cluster{}, err
	}
	document, err := yamledit.Parse(raw)
	if err != nil {
		return Cluster{}, fmt.Errorf("%s: invalid YAML%s", path, NearLine(err))
	}
	return clusterOf(path, document.Docs()[0])
}

// clusterOf reads the content of the cluster's topology file at path.
func clusterOf(path string, root *yamledit.Node) (Cluster, error) {
	var file struct {
		Name        string     `yaml:"name"`
		ID          int        `yaml:"id"`
		APIHostname string     `yaml:"api_hostname"`
		Kubernetes  string     `yaml:"kubernetes_version"`
		Hosts       []string   `yaml:"hosts"`
		DNS         ClusterDNS `yaml:"dns"`
		Etcd        struct {
			Backups *EtcdBackups `yaml:"backups"`
		} `yaml:"etcd"`
		NodePools map[string]struct {
			Role   string `yaml:"role"`
			Taints []struct {
				Effect string `yaml:"effect"`
			} `yaml:"taints"`
			Nodes map[string]struct {
				Host        string `yaml:"host"`
				StoragePool string `yaml:"storage_pool"`
				IPLastOctet int    `yaml:"ip_last_octet"`
				VCPU        any    `yaml:"vcpu"`
				CPUPool     string `yaml:"cpu_pool"`
				DataDisks   map[string]struct {
					StoragePool string `yaml:"storage_pool"`
				} `yaml:"data_disks"`
			} `yaml:"nodes"`
		} `yaml:"node_pools"`
	}
	if err := root.Decode(&file); err != nil {
		return Cluster{}, fmt.Errorf("%s: %w", path, err)
	}
	c := Cluster{Name: file.Name, ID: file.ID, APIHostname: file.APIHostname, KubernetesVersion: file.Kubernetes, Hosts: file.Hosts, DNS: file.DNS, EtcdBackups: file.Etcd.Backups, Pools: make([]string, 0, len(file.NodePools)), path: path}
	if telemetry := root.Get("telemetry"); telemetry.Exists() {
		c.telemetry = telemetry
	}
	if certificates := root.Get("certificates"); certificates.Exists() {
		c.certificates = certificates
	}
	for pool, p := range file.NodePools {
		c.Pools = append(c.Pools, pool)
		tainted := false
		for _, taint := range p.Taints {
			tainted = tainted || taint.Effect != "PreferNoSchedule"
		}
		for name, node := range p.Nodes {
			n := Node{Name: name, Host: node.Host, ControlPlane: p.Role == "controlplane", IPLastOctet: node.IPLastOctet, Tainted: tainted, StoragePool: node.StoragePool, ExclusiveCPUs: node.CPUPool == "exclusive"}
			n.VCPUs, _ = WholeNumber(node.VCPU)
			for key, disk := range node.DataDisks {
				n.DataDisks = append(n.DataDisks, DataDisk{Key: key, Pool: cmp.Or(disk.StoragePool, node.StoragePool)})
			}
			sort.Slice(n.DataDisks, func(i, j int) bool { return n.DataDisks[i].Key < n.DataDisks[j].Key })
			c.Nodes = append(c.Nodes, n)
			c.HasDataDisks = c.HasDataDisks || len(n.DataDisks) > 0
		}
	}
	sort.Slice(c.Nodes, func(i, j int) bool { return c.Nodes[i].Name < c.Nodes[j].Name })
	sort.Strings(c.Pools)
	return c, nil
}

// WholeNumber reads a decoded YAML number that is whole, such as 99 or 99.0.
func WholeNumber(value any) (int, bool) {
	switch n := value.(type) {
	case int:
		return n, true
	case float64:
		return int(n), n == math.Trunc(n)
	}
	return 0, false
}

// Clusters returns the names of the clusters the topology of the project at root has a file for, sorted.
func Clusters(root string) ([]string, error) { return fileNames(root, ClusterFile("", "")) }

// Hosts returns the names of the hosts the topology of the project at root has a file for, sorted.
func Hosts(root string) ([]string, error) { return fileNames(root, HostFile("", "")) }

// VSwitchNames returns the names of the vSwitches the topology of the project at root has a file for, sorted.
func VSwitchNames(root string) ([]string, error) { return fileNames(root, VSwitchFile("", "")) }

// fileNames returns the names, without .yaml, of the topology files beside the one at rel in the project at root, sorted. A folder that
// is not there has none; one that can't be read is an error, and so is an entry that is neither a regular file nor a link to one.
func fileNames(root, rel string) ([]string, error) {
	folder := filepath.Dir(rel)
	entries, err := os.ReadDir(filepath.Join(root, folder))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), ".yaml")
		if !ok {
			continue
		}
		info, err := os.Stat(filepath.Join(root, folder, entry.Name()))
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s: expected a regular file", filepath.ToSlash(filepath.Join(folder, entry.Name())))
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

// VSwitch is what the commands read from a vSwitch's topology file.
type VSwitch struct {
	Path       string
	ProviderID int
	Name       string
	VLAN       int
	Clusters   map[string]bool // the clusters on it
	Blocks     map[string][]AddressBlock
}

// AddressBlock is a block of public addresses a cluster may hand out.
type AddressBlock struct {
	IP     string `yaml:"ip"`
	Prefix int    `yaml:"prefix"`
}

// AddressBlocks returns the cluster's address blocks in the one of the vSwitches it is on, in file order; none when it is on none.
func AddressBlocks(switches []VSwitch, cluster string) ([]AddressBlock, error) {
	if err := checkOneVSwitch(switches, cluster); err != nil {
		return nil, err
	}
	for _, v := range switches {
		if v.Clusters[cluster] {
			return v.Blocks[cluster], nil
		}
	}
	return nil, nil
}

// checkOneVSwitch refuses a cluster that more than one of the vSwitches lists.
func checkOneVSwitch(switches []VSwitch, cluster string) error {
	if on := SwitchesListing(switches, cluster); len(on) > 1 {
		return fmt.Errorf("cluster %s is in more than one vSwitch file: %s", cluster, strings.Join(on, ", "))
	}
	return nil
}

// SwitchesListing returns the names of the vSwitches among switches that list the cluster, in their order.
func SwitchesListing(switches []VSwitch, cluster string) []string {
	var names []string
	for _, v := range switches {
		if v.Clusters[cluster] {
			names = append(names, v.Name)
		}
	}
	return names
}

// OtherVSwitches reads the vSwitch files of the project at root, sorted by file name, each one's content taken from read, without the
// vSwitch of that name, whose file it does not read.
func OtherVSwitches(read Reader, root, name string) ([]VSwitch, error) {
	return eachVSwitch(read, root, name, (*VSwitch).take)
}

// ParseVSwitch reads a vSwitch's topology file from raw, the content of the file at path.
func ParseVSwitch(path string, raw []byte) (VSwitch, error) {
	v := VSwitch{Path: path}
	document, err := yamledit.Parse(raw)
	if err == nil {
		err = v.take(document.Docs()[0])
	}
	if err != nil {
		return VSwitch{}, fmt.Errorf("%s: %w", path, err)
	}
	return v, nil
}

// take reads all of the vSwitch but its path from the document.
func (v *VSwitch) take(document *yamledit.Node) error {
	var file struct {
		ProviderID int    `yaml:"provider_id"`
		Name       string `yaml:"name"`
		VLAN       int    `yaml:"vlan"`
	}
	if err := document.Decode(&file); err != nil {
		return err
	}
	v.ProviderID, v.Name, v.VLAN = file.ProviderID, file.Name, file.VLAN
	return v.takeClusters(document)
}

// VSwitchClusters is OtherVSwitches with none left out and only the name, the clusters and their address blocks of each, so no other field is judged.
func VSwitchClusters(read Reader, root string) ([]VSwitch, error) {
	return eachVSwitch(read, root, "", func(v *VSwitch, document *yamledit.Node) error {
		v.Name = strings.TrimSuffix(filepath.Base(v.Path), ".yaml")
		return v.takeClusters(document)
	})
}

func (v *VSwitch) takeClusters(document *yamledit.Node) error {
	var clusters map[string]struct {
		Addresses []AddressBlock `yaml:"addresses"`
	}
	if err := document.Get("clusters").Decode(&clusters); err != nil {
		return err
	}
	v.Clusters, v.Blocks = make(map[string]bool, len(clusters)), make(map[string][]AddressBlock, len(clusters))
	for c, on := range clusters {
		v.Clusters[c], v.Blocks[c] = true, on.Addresses
	}
	return nil
}

// OtherVSwitchIDs is OtherVSwitches with only the name and provider_id of each, so no other field is judged.
func OtherVSwitchIDs(read Reader, root, name string) ([]VSwitch, error) {
	return eachVSwitch(read, root, name, func(v *VSwitch, document *yamledit.Node) error {
		v.Name = strings.TrimSuffix(filepath.Base(v.Path), ".yaml")
		return document.Get("provider_id").Decode(&v.ProviderID)
	})
}

// eachVSwitch decodes each vSwitch file but that of name.
func eachVSwitch(read Reader, root, name string, take func(*VSwitch, *yamledit.Node) error) ([]VSwitch, error) {
	names, err := VSwitchNames(root)
	if err != nil {
		return nil, err
	}
	switches := make([]VSwitch, 0, len(names))
	for _, n := range names {
		if n == name {
			continue
		}
		path := VSwitchFile(root, n)
		raw, err := readNamed(read, root, VSwitchKind, n)
		if err != nil {
			return nil, err
		}
		v := VSwitch{Path: path}
		document, err := yamledit.Parse(raw)
		if err == nil {
			err = take(&v, document.Docs()[0])
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		switches = append(switches, v)
	}
	return switches, nil
}
