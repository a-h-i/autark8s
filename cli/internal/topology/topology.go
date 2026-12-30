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
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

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
	StoragePool  string     // the system disk's
	DataDisks    []DataDisk // sorted by key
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
		NodePools   map[string]struct {
			Role  string `yaml:"role"`
			Nodes map[string]struct {
				Host        string `yaml:"host"`
				StoragePool string `yaml:"storage_pool"`
				IPLastOctet int    `yaml:"ip_last_octet"`
				DataDisks   map[string]struct {
					StoragePool string `yaml:"storage_pool"`
				} `yaml:"data_disks"`
			} `yaml:"nodes"`
		} `yaml:"node_pools"`
	}
	if err := root.Decode(&file); err != nil {
		return Cluster{}, fmt.Errorf("%s: %w", path, err)
	}
	c := Cluster{Name: file.Name, ID: file.ID, APIHostname: file.APIHostname, KubernetesVersion: file.Kubernetes, Hosts: file.Hosts, DNS: file.DNS, Pools: make([]string, 0, len(file.NodePools)), path: path}
	if telemetry := root.Get("telemetry"); telemetry.Exists() {
		c.telemetry = telemetry
	}
	if certificates := root.Get("certificates"); certificates.Exists() {
		c.certificates = certificates
	}
	for pool, p := range file.NodePools {
		c.Pools = append(c.Pools, pool)
		for name, node := range p.Nodes {
			n := Node{Name: name, Host: node.Host, ControlPlane: p.Role == "controlplane", IPLastOctet: node.IPLastOctet, StoragePool: node.StoragePool}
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

// checkEveryDocument refuses a broken document after the one that is decoded: CheckFile passes it, whatever its name says.
func checkEveryDocument(path string, raw []byte) error {
	if _, err := yamledit.Parse(raw); err != nil {
		return fmt.Errorf("%s: invalid YAML%s", path, NearLine(err))
	}
	return nil
}

// Clusters returns the names of the clusters the topology of the project at root has, sorted.
func Clusters(root string) ([]string, error) { return fileNames(root, ClusterFile("", "*")) }

// Hosts returns the names of the hosts the topology of the project at root has, sorted.
func Hosts(root string) ([]string, error) { return fileNames(root, HostFile("", "*")) }

// VSwitchNames returns the names of the vSwitches the topology of the project at root has a file for, sorted.
func VSwitchNames(root string) ([]string, error) { return fileNames(root, VSwitchFile("", "*")) }

// fileNames returns the names, without .yaml, of the files in the project at root that the pattern matches, sorted.
func fileNames(root, pattern string) ([]string, error) {
	files, err := fs.Glob(os.DirFS(root), pattern)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(files))
	for _, file := range files {
		names = append(names, strings.TrimSuffix(filepath.Base(file), ".yaml"))
	}
	sort.Strings(names)
	return names, nil
}

// ClusterIDs returns the name each cluster file of the project at root gives, by the file's ID.
func ClusterIDs(root string) (map[int]string, error) {
	names, err := Clusters(root)
	if err != nil {
		return nil, err
	}
	ids := map[int]string{}
	for _, name := range names {
		c, err := ReadCluster(root, name)
		if err != nil {
			return nil, err
		}
		ids[c.ID] = c.Name
	}
	return ids, nil
}

// Host is what the commands read from a host's topology file.
type Host struct {
	Address      string
	CPUs         CPUs
	VolumeGroups []string          // sorted
	Storage      *Storage          // nil when the file has no storage block
	DriveTypes   map[string]string // nvme, ssd or hdd, by drive id
}

// CPUs are the CPU numbers of a host's exclusive and shared pools.
type CPUs struct {
	Exclusive []int `yaml:"exclusive"`
	Shared    []int `yaml:"shared"`
}

// Storage is a host's storage block.
type Storage struct {
	Arrays       map[string]Array  `yaml:"arrays"`
	System       Volume            `yaml:"system"`
	VolumeGroups map[string]Volume `yaml:"volume_groups"`
}

// Array is a RAID array over drives, by their ids.
type Array struct {
	RAID   string   `yaml:"raid"`
	Drives []string `yaml:"drives"`
}

// Volume is the system's storage or a volume group, on a drive or an array.
type Volume struct {
	On        string `yaml:"on"`
	Encrypted bool   `yaml:"encrypted"`
}

// CheckIPv4 refuses an address that is not an IPv4 address.
func CheckIPv4(address string) error {
	if addr, err := netip.ParseAddr(address); err != nil || !addr.Is4() {
		return fmt.Errorf("address %q is not an IPv4 address", address)
	}
	return nil
}

// ReadHostAddress reads the address of the host in the project at root, and refuses one that is not an IPv4 address.
func ReadHostAddress(root, host string) (string, error) {
	h, err := ReadHost(root, host)
	if err != nil {
		return "", err
	}
	if err := CheckIPv4(h.Address); err != nil {
		return "", fmt.Errorf("%s: %w", HostFile(root, host), err)
	}
	return h.Address, nil
}

// ReadHost reads the topology file of the host in the project at root.
func ReadHost(root, host string) (Host, error) {
	var file struct {
		Address  string   `yaml:"address"`
		CPUs     CPUs     `yaml:"cpus"`
		Storage  *Storage `yaml:"storage"`
		Hardware struct {
			Drives []struct {
				ID   string `yaml:"id"`
				Type string `yaml:"type"`
			} `yaml:"drives"`
		} `yaml:"hardware"`
	}
	raw, err := ReadNamed(root, HostKind, host)
	if errors.Is(err, os.ErrNotExist) {
		return Host{}, NoHostFile(host)
	} else if err != nil {
		return Host{}, err
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return Host{}, fmt.Errorf("%s: %w", HostFile(root, host), err)
	}
	if err := checkEveryDocument(HostFile(root, host), raw); err != nil {
		return Host{}, err
	}
	h := Host{Address: file.Address, CPUs: file.CPUs, Storage: file.Storage, DriveTypes: make(map[string]string, len(file.Hardware.Drives))}
	if h.Storage != nil {
		h.VolumeGroups = slices.Sorted(maps.Keys(h.Storage.VolumeGroups))
	}
	for _, d := range file.Hardware.Drives {
		h.DriveTypes[d.ID] = d.Type
	}
	return h, nil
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

// AddressBlocks returns the cluster's address blocks in its vSwitch file, in file order; none when it is on no vSwitch.
func AddressBlocks(root, cluster string) ([]AddressBlock, error) {
	switches, err := VSwitches(root)
	if err != nil {
		return nil, err
	}
	var on []string
	var blocks []AddressBlock
	for _, v := range switches {
		if v.Clusters[cluster] {
			on, blocks = append(on, v.Name), v.Blocks[cluster]
		}
	}
	if len(on) > 1 {
		return nil, fmt.Errorf("cluster %s is in more than one vSwitch file: %s", cluster, strings.Join(on, ", "))
	}
	return blocks, nil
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

// VSwitches reads the vSwitch files of the project at root, sorted by file name.
func VSwitches(root string) ([]VSwitch, error) { return OtherVSwitches(os.ReadFile, root, "") }

// OtherVSwitches is VSwitches with each file's content taken from read, and without the vSwitch of that name, whose file it does not read.
func OtherVSwitches(read Reader, root, name string) ([]VSwitch, error) {
	return eachVSwitch(read, root, name, func(document *yamledit.Node, v *VSwitch) error {
		var file struct {
			ProviderID int    `yaml:"provider_id"`
			Name       string `yaml:"name"`
			VLAN       int    `yaml:"vlan"`
			Clusters   map[string]struct {
				Addresses []AddressBlock `yaml:"addresses"`
			} `yaml:"clusters"`
		}
		if err := document.Decode(&file); err != nil {
			return err
		}
		v.ProviderID, v.Name, v.VLAN = file.ProviderID, file.Name, file.VLAN
		v.Clusters, v.Blocks = make(map[string]bool, len(file.Clusters)), make(map[string][]AddressBlock, len(file.Clusters))
		for c, on := range file.Clusters {
			v.Clusters[c], v.Blocks[c] = true, on.Addresses
		}
		return nil
	})
}

// OtherVSwitchIDs is OtherVSwitches with only the name and provider_id of each, so no other field is judged.
func OtherVSwitchIDs(read Reader, root, name string) ([]VSwitch, error) {
	return eachVSwitch(read, root, name, func(document *yamledit.Node, v *VSwitch) error {
		v.Name = strings.TrimSuffix(filepath.Base(v.Path), ".yaml")
		return document.Get("provider_id").Decode(&v.ProviderID)
	})
}

// eachVSwitch decodes each vSwitch file but that of name.
func eachVSwitch(read Reader, root, name string, decode func(*yamledit.Node, *VSwitch) error) ([]VSwitch, error) {
	files, err := fs.Glob(os.DirFS(root), VSwitchFile("", "*"))
	if err != nil {
		return nil, err
	}
	switches := make([]VSwitch, 0, len(files))
	for _, f := range files {
		path := filepath.Join(root, f)
		if path == VSwitchFile(root, name) {
			continue
		}
		raw, err := readNamed(read, root, VSwitchKind, strings.TrimSuffix(filepath.Base(f), ".yaml"))
		if err != nil {
			return nil, err
		}
		v := VSwitch{Path: path}
		document, err := yamledit.Parse(raw)
		if err == nil {
			err = decode(document.Docs()[0], &v)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		switches = append(switches, v)
	}
	return switches, nil
}
