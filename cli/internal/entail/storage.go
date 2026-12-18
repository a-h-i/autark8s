// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// disk is a data disk with the storage its volume group is on.
type disk struct {
	node, key string
	drive     string // nvme, ssd or hdd
	raid      string // the RAID level, or none
	encrypted bool
	best      bool // the node's best data disk
}

// base is the storage type without its RAID level.
func (d disk) base() string {
	if d.encrypted {
		return d.drive + "-encrypted"
	}
	return d.drive
}

// storageType names the storage: the drive type, the RAID level and the encryption.
func (d disk) storageType() string {
	name := d.drive
	if d.raid != "none" {
		name += "-raid" + d.raid
	}
	if d.encrypted {
		name += "-encrypted"
	}
	return name
}

// clusterDisks returns every data disk of the cluster, by node and key. A node's best disk is its first by drive type,
// then by key.
func clusterDisks(root string, c topology.Cluster) ([]disk, error) {
	var disks []disk
	for _, n := range c.Nodes {
		first := len(disks)
		for _, d := range n.DataDisks {
			s, err := diskStorage(root, n, d)
			if err != nil {
				return nil, err
			}
			disks = append(disks, s)
		}
		if own := disks[first:]; len(own) > 0 {
			best := slices.MinFunc(slices.Clone(own), func(a, b disk) int {
				return cmp.Or(cmp.Compare(rank(a.drive), rank(b.drive)), strings.Compare(a.key, b.key))
			})
			for i := range own {
				own[i].best = own[i].key == best.key
			}
		}
	}
	return disks, nil
}

func rank(drive string) int {
	if i := slices.Index([]string{"nvme", "ssd", "hdd"}, drive); i >= 0 {
		return i
	}
	return 3
}

// diskStorage finds the storage of the host's volume group the disk is in; the pool images is on the system's.
func diskStorage(root string, n topology.Node, d topology.DataDisk) (disk, error) {
	out := disk{node: n.Name, key: d.Key, raid: "none"}
	refuse := func(format string, args ...any) (disk, error) {
		return disk{}, fmt.Errorf("%s: data disk %s in pool %s: %s", n.Name, d.Key, d.Pool, fmt.Sprintf(format, args...))
	}
	file := filepath.ToSlash(topology.HostFile("", n.Host))
	if _, err := os.Stat(topology.HostFile(root, n.Host)); errors.Is(err, os.ErrNotExist) {
		return refuse("no host file %s", file)
	}
	host, err := topology.ReadHost(root, n.Host)
	if err != nil {
		return disk{}, err
	}
	if host.Storage == nil {
		return refuse("host %s has no storage block; add one to %s", n.Host, file)
	}
	volume := host.Storage.System
	if d.Pool != "images" {
		group, ok := host.Storage.VolumeGroups[d.Pool]
		if !ok {
			return refuse("host %s's storage block has no volume group %s; use one of its volume groups, or images", n.Host, d.Pool)
		}
		volume = group
	}
	out.encrypted = volume.Encrypted
	drives := []string{volume.On}
	if array, ok := host.Storage.Arrays[volume.On]; ok {
		drives, out.raid = array.Drives, array.RAID
	}
	var types []string
	for _, id := range drives {
		t := host.DriveTypes[id]
		if t == "" {
			return refuse("the drive %s has no type in the hardware.drives of host %s; run autark8s host pull %s", id, n.Host, n.Host)
		}
		types = append(types, t)
	}
	types = unique(types)
	if len(types) != 1 {
		return refuse("volume group %s of host %s is on drives of different types (%s); put it on drives of one type", d.Pool, n.Host, strings.Join(types, ", "))
	}
	out.drive = types[0]
	return out, nil
}

// class is a StorageClass to render.
type class struct {
	name, key, drive, raid string
	encrypted              bool
	nodes                  []string
	limited                bool // to its nodes
}

// storageClasses returns the classes by name. A key on one type of storage has one class, named after the type. A key on
// types that differ in RAID has one named after what every disk offers, and one per RAID level, limited to its nodes.
func storageClasses(disks []disk) []class {
	var all []class
	for _, key := range unique(collect(disks, func(d disk) string { return d.key })) {
		of := filter(disks, func(d disk) bool { return d.key == key })
		add := func(name, raid string, of []disk, limited bool) {
			nodes := unique(collect(of, func(d disk) string { return d.node }))
			all = append(all, class{name, key, of[0].drive, raid, of[0].encrypted, nodes, limited})
		}
		types := unique(collect(of, disk.storageType))
		if len(types) == 1 {
			add(types[0], of[0].raid, of, false)
			continue
		}
		base := of[0].base()
		add(base, "none", of, false)
		for _, t := range types {
			if t != base {
				same := filter(of, func(d disk) bool { return d.storageType() == t })
				add(t, same[0].raid, same, true)
			}
		}
	}
	slices.SortStableFunc(all, func(a, b class) int { return strings.Compare(a.name, b.name) })
	return all
}

// refuseConflicts refuses a key whose disks differ in more than RAID, and a class that two keys would render.
func refuseConflicts(disks []disk) error {
	var problems []string
	for _, key := range unique(collect(disks, func(d disk) string { return d.key })) {
		of := filter(disks, func(d disk) bool { return d.key == key })
		if len(unique(collect(of, disk.base))) > 1 {
			problems = append(problems, fmt.Sprintf("the data disk key %s has two types: %s; give those disks different keys, or put them on storage that differs in RAID at most",
				key, strings.Join(unique(collect(of, func(d disk) string { return d.storageType() + " on " + d.node })), ", ")))
		}
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "\n"))
	}
	all := storageClasses(disks)
	for _, name := range unique(collect(all, func(c class) string { return c.name })) {
		of := filter(all, func(c class) bool { return c.name == name })
		if len(of) < 2 {
			continue
		}
		var uses []string
		for _, c := range of {
			for _, n := range c.nodes {
				uses = append(uses, fmt.Sprintf("%q on %s", c.key, n))
			}
		}
		problems = append(problems, fmt.Sprintf("the storage type %s has two data disk keys: %s; give those disks one key", name, strings.Join(unique(uses), ", ")))
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "\n"))
	}
	return nil
}

type storageLabels struct {
	Drive     string `yaml:"autark8s.org/storage-drive"`
	RAID      string `yaml:"autark8s.org/storage-raid"`
	Encrypted string `yaml:"autark8s.org/storage-encrypted"`
}

type storageClass struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	Metadata   struct {
		Name   string        `yaml:"name"`
		Labels storageLabels `yaml:"labels"`
	} `yaml:"metadata"`
	Provisioner string `yaml:"provisioner"`
	Parameters  struct {
		FSType      string `yaml:"csi.storage.k8s.io/fstype"`
		DeviceClass string `yaml:"topolvm.io/device-class,omitempty"`
	} `yaml:"parameters"`
	ReclaimPolicy     string         `yaml:"reclaimPolicy"`
	BindingMode       string         `yaml:"volumeBindingMode"`
	Expansion         bool           `yaml:"allowVolumeExpansion"`
	AllowedTopologies []topologyTerm `yaml:"allowedTopologies,omitempty"`
}

type topologyTerm struct {
	Labels []labelValues `yaml:"matchLabelExpressions"`
}

type labelValues struct {
	Key    string   `yaml:"key"`
	Values []string `yaml:"values"`
}

func newStorageClass(name, deviceClass string, labels storageLabels) storageClass {
	s := storageClass{APIVersion: "storage.k8s.io/v1", Kind: "StorageClass", Provisioner: "topolvm.io",
		ReclaimPolicy: "Delete", BindingMode: "WaitForFirstConsumer", Expansion: true}
	s.Metadata.Name, s.Metadata.Labels = name, labels
	s.Parameters.FSType, s.Parameters.DeviceClass = "xfs", deviceClass
	return s
}

// classes are the StorageClasses, and any-disk, which names no device class: a volume then comes from its node's best disk.
func classes(disks []disk) []any {
	var docs []any
	for _, c := range storageClasses(disks) {
		s := newStorageClass(c.name, c.key, storageLabels{c.drive, c.raid, fmt.Sprint(c.encrypted)})
		if c.limited {
			s.AllowedTopologies = []topologyTerm{{[]labelValues{{"topology.topolvm.io/node", c.nodes}}}}
		}
		docs = append(docs, s)
	}
	best := filter(disks, func(d disk) bool { return d.best })
	shared := func(value func(disk) string) string {
		if values := unique(collect(best, value)); len(values) == 1 {
			return values[0]
		}
		return "mixed"
	}
	return append(docs, newStorageClass("any-disk", "", storageLabels{
		shared(func(d disk) string { return d.drive }),
		shared(func(d disk) string { return d.raid }),
		shared(func(d disk) string { return fmt.Sprint(d.encrypted) }),
	}))
}

type deviceClass struct {
	Name        string `yaml:"name"`
	VolumeGroup string `yaml:"volume-group"`
	SpareGB     int    `yaml:"spare-gb"`
	Default     bool   `yaml:"default,omitempty"`
}

type matchExpression struct {
	Key      string   `yaml:"key"`
	Operator string   `yaml:"operator"`
	Values   []string `yaml:"values"`
}

type selectorTerm struct {
	Expressions []matchExpression `yaml:"matchExpressions"`
}

type affinity struct {
	Node struct {
		Required struct {
			Terms []selectorTerm `yaml:"nodeSelectorTerms"`
		} `yaml:"requiredDuringSchedulingIgnoredDuringExecution"`
	} `yaml:"nodeAffinity"`
}

type toleration struct {
	Operator string `yaml:"operator"`
}

// placement pins a DaemonSet to its nodes, whatever their taints.
type placement struct {
	Affinity    affinity     `yaml:"affinity"`
	Tolerations []toleration `yaml:"tolerations"`
}

type lvmd struct {
	DeviceClasses []deviceClass `yaml:"deviceClasses"`
	placement     `yaml:",inline"`
	Additional    []lvmd `yaml:"additionalConfigs,omitempty"`
}

func on(nodes []string) placement {
	p := placement{Tolerations: []toleration{{"Exists"}}}
	p.Affinity.Node.Required.Terms = []selectorTerm{{[]matchExpression{{"kubernetes.io/hostname", "In", nodes}}}}
	return p
}

// lvmds has one lvmd per group of nodes with the same data disk keys, by those keys. The node's best disk is the lvmd's
// default device class.
func lvmds(disks []disk) []lvmd {
	keys := map[string]string{} // by node
	for _, d := range disks {
		keys[d.node] = strings.TrimPrefix(keys[d.node]+","+d.key, ",")
	}
	nodes := unique(collect(disks, func(d disk) string { return d.node }))
	var groups []lvmd
	for _, id := range unique(collect(nodes, func(n string) string { return keys[n] })) {
		in := filter(nodes, func(n string) bool { return keys[n] == id })
		g := lvmd{placement: on(in)}
		for _, d := range filter(disks, func(d disk) bool { return d.node == in[0] }) {
			g.DeviceClasses = append(g.DeviceClasses, deviceClass{d.key, d.key, 10, d.best})
		}
		groups = append(groups, g)
	}
	return groups
}

// nodesPatch patches TopoLVM's HelmRelease with the nodes' storage; nil without a data disk.
func nodesPatch(disks []disk) any {
	if len(disks) == 0 {
		return nil
	}
	groups := lvmds(disks)
	first := groups[0]
	first.Additional = groups[1:]
	type values struct {
		LVMD lvmd      `yaml:"lvmd"`
		Node placement `yaml:"node"`
	}
	type spec struct {
		Values values `yaml:"values"`
	}
	return struct {
		APIVersion string   `yaml:"apiVersion"`
		Kind       string   `yaml:"kind"`
		Metadata   metadata `yaml:"metadata"`
		Spec       spec     `yaml:"spec"`
	}{"helm.toolkit.fluxcd.io/v2", "HelmRelease", metadata{Name: "topolvm", Namespace: "topolvm-system"},
		spec{values{first, on(unique(collect(disks, func(d disk) string { return d.node })))}}}
}

func collect[T any](from []T, value func(T) string) []string {
	out := make([]string, len(from))
	for i, v := range from {
		out[i] = value(v)
	}
	return out
}

func filter[T any](from []T, keep func(T) bool) []T {
	var out []T
	for _, v := range from {
		if keep(v) {
			out = append(out, v)
		}
	}
	return out
}

// unique returns the values once each, sorted.
func unique(values []string) []string {
	return slices.Compact(slices.Sorted(slices.Values(values)))
}
