// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// hosts: h1 has volume groups on NVMe (vms, encrypted), on a second NVMe (fast), on a mirror of two HDDs (bulk, encrypted)
// and on an SSD (spin). h2 has an array of an HDD and an SSD. h3 has no storage block. h4 has a volume group on a drive with
// no type. h5's system and vms are on a mirror of two HDDs. h6 has vms on one HDD, encrypted.
var hosts = map[string]string{
	"h1": `storage:
  arrays: { mirror: { raid: 1, drives: [hdd-a, hdd-b] } }
  system: { on: nvme-a, encrypted: true }
  volume_groups:
    vms: { on: nvme-a, encrypted: true }
    fast: { on: nvme-b, encrypted: false }
    bulk: { on: mirror, encrypted: true }
    spin: { on: ssd-a, encrypted: false }
hardware: { drives: [{ id: hdd-a, type: hdd }, { id: hdd-b, type: hdd }, { id: nvme-a, type: nvme }, { id: nvme-b, type: nvme }, { id: ssd-a, type: ssd }] }
`,
	"h2": `storage:
  arrays: { mixed: { raid: 1, drives: [hdd-a, ssd-a] } }
  system: { on: nvme-a, encrypted: true }
  volume_groups: { bulk: { on: mixed, encrypted: true } }
hardware: { drives: [{ id: hdd-a, type: hdd }, { id: ssd-a, type: ssd }, { id: nvme-a, type: nvme }] }
`,
	"h3": "hardware: {}\n",
	"h4": `storage:
  system: { on: nvme-a, encrypted: true }
  volume_groups: { ghost: { on: nvme-z, encrypted: true } }
hardware: { drives: [{ id: nvme-a, type: nvme }] }
`,
	"h5": `storage:
  arrays: { system: { raid: 1, drives: [hdd-a, hdd-b] } }
  system: { on: system, encrypted: true }
  volume_groups: { vms: { on: system, encrypted: true } }
hardware: { drives: [{ id: hdd-a, type: hdd }, { id: hdd-b, type: hdd }] }
`,
	"h6": `storage:
  system: { on: nvme-a, encrypted: true }
  volume_groups: { vms: { on: hdd-a, encrypted: true } }
hardware: { drives: [{ id: nvme-a, type: nvme }, { id: hdd-a, type: hdd }] }
`,
}

const ownFile = "kubernetes/t/controllers/kustomization.yaml"

func write(t *testing.T, root, rel, text string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, root, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// newProject has the cluster t, with the node lines, on the hosts above.
func newProject(t *testing.T, nodes ...string) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, "autark8s.yaml", "observability: { base_remote_url: https://ingest.example.com/acme }\n")
	for name, text := range hosts {
		write(t, root, "topology/hosts/"+name+".yaml", text)
	}
	write(t, root, ownFile, "kind: Kustomization\nresources:\n  - ours\n")
	setNodes(t, root, nodes...)
	return root
}

func setNodes(t *testing.T, root string, nodes ...string) {
	t.Helper()
	write(t, root, "topology/clusters/t.yaml", "name: t\nid: 7\nnode_pools:\n  workers:\n    role: worker\n    nodes:\n      "+strings.Join(nodes, "\n      ")+"\n")
}

func sync(t *testing.T, root string) Plan {
	t.Helper()
	p, err := For(root, "t")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Write(); err != nil {
		t.Fatal(err)
	}
	return p
}

func changes(p Plan) []string {
	var out []string
	for _, c := range p.Changes {
		out = append(out, string(c.Action)+" "+strings.TrimPrefix(c.Path, "kubernetes/"))
	}
	return out
}

func documents[T any](t *testing.T, text string) []T {
	t.Helper()
	var docs []T
	for d := yaml.NewDecoder(strings.NewReader(text)); ; {
		var doc T
		if err := d.Decode(&doc); errors.Is(err, io.EOF) {
			return docs
		} else if err != nil {
			t.Fatal(err)
		}
		docs = append(docs, doc)
	}
}

// classLines has a line per StorageClass: its name, device class, drive, RAID level, encryption and the nodes it is limited to.
func classLines(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	for _, c := range documents[storageClass](t, read(t, root, "kubernetes/t/controllers/generated/storage-classes.yaml")) {
		l := c.Metadata.Labels
		line := strings.Join([]string{c.Metadata.Name, "key=" + c.Parameters.DeviceClass, l.Drive, l.RAID, l.Encrypted}, " ")
		for _, term := range c.AllowedTopologies {
			line += " on " + term.Labels[0].Key + " " + strings.Join(term.Labels[0].Values, ",")
		}
		out = append(out, line)
	}
	return out
}

// lvmdLines has a line per lvmd: its device classes, the default one starred, and its nodes; then the node plugin's nodes.
func lvmdLines(t *testing.T, root string) []string {
	t.Helper()
	docs := documents[struct {
		Spec struct {
			Values struct {
				LVMD lvmd
				Node placement
			}
		}
	}](t, read(t, root, "kubernetes/t/controllers/generated/topolvm-nodes-patch.yaml"))
	values := docs[0].Spec.Values
	nodes := func(p placement) string {
		if len(p.Tolerations) != 1 || p.Tolerations[0].Operator != "Exists" {
			t.Errorf("tolerations %v", p.Tolerations)
		}
		e := p.Affinity.Node.Required.Terms[0].Expressions[0]
		if e.Key != "kubernetes.io/hostname" || e.Operator != "In" {
			t.Errorf("affinity %+v", e)
		}
		return strings.Join(e.Values, ",")
	}
	var out []string
	for _, l := range append([]lvmd{values.LVMD}, values.LVMD.Additional...) {
		var keys []string
		for _, d := range l.DeviceClasses {
			if d.VolumeGroup != d.Name || d.SpareGB != 10 {
				t.Errorf("device class %+v", d)
			}
			if d.Default {
				d.Name += "*"
			}
			keys = append(keys, d.Name)
		}
		out = append(out, strings.Join(keys, ",")+" on "+nodes(l.placement))
	}
	return append(out, "plugin on "+nodes(values.Node))
}

func TestStorageClassesAndNodesFollowTheDataDisks(t *testing.T) {
	for name, c := range map[string]struct{ nodes, classes, lvmds []string }{
		"one type on two nodes": {
			[]string{"w1: { host: h1, storage_pool: vms, data_disks: { data: {} } }", "w2: { host: h1, storage_pool: vms, data_disks: { data: {} } }"},
			[]string{"nvme-encrypted key=data nvme none true", "any-disk key= nvme none true"},
			[]string{"data* on w1,w2", "plugin on w1,w2"},
		},
		"two types on one node, the best its default": {
			[]string{"w1: { host: h1, storage_pool: vms, data_disks: { bulk: { storage_pool: bulk }, data: {}, ssd: { storage_pool: spin } } }"},
			[]string{"hdd-raid1-encrypted key=bulk hdd 1 true", "nvme-encrypted key=data nvme none true", "ssd key=ssd ssd none false", "any-disk key= nvme none true"},
			[]string{"bulk,data*,ssd on w1", "plugin on w1"},
		},
		"two disks of one drive type, the first by name its default": {
			[]string{"w1: { host: h1, storage_pool: vms, data_disks: { quick: { storage_pool: fast }, data: {} } }"},
			[]string{"nvme key=quick nvme none false", "nvme-encrypted key=data nvme none true", "any-disk key= nvme none true"},
			[]string{"data*,quick on w1", "plugin on w1"},
		},
		"a disk in images is on the system's storage": {
			[]string{"w1: { host: h1, storage_pool: fast, data_disks: { data: { storage_pool: images } } }", "w2: { host: h5, storage_pool: vms, data_disks: { bulk: { storage_pool: images } } }"},
			[]string{"hdd-raid1-encrypted key=bulk hdd 1 true", "nvme-encrypted key=data nvme none true", "any-disk key= mixed mixed true"},
			[]string{"bulk* on w2", "data* on w1", "plugin on w1,w2"},
		},
		"nodes grouped by their keys, one without a disk left out": {
			[]string{
				"w1: { host: h1, storage_pool: vms, data_disks: { data: {} } }",
				"w2: { host: h1, storage_pool: vms, data_disks: { data: {}, bulk: { storage_pool: bulk } } }",
				"w3: { host: h1, storage_pool: vms, data_disks: { bulk: { storage_pool: bulk } } }",
				"w4: { host: h1, storage_pool: vms, data_disks: { data: {} } }",
				"w5: { host: h1, storage_pool: vms }",
			},
			[]string{"hdd-raid1-encrypted key=bulk hdd 1 true", "nvme-encrypted key=data nvme none true", "any-disk key= mixed mixed true"},
			[]string{"bulk* on w3", "bulk,data* on w2", "data* on w1,w4", "plugin on w1,w2,w3,w4"},
		},
		"a key on plain and mirrored storage": {
			[]string{"w1: { host: h6, storage_pool: vms, data_disks: { data: {} } }", "w2: { host: h5, storage_pool: vms, data_disks: { data: {} } }", "w3: { host: h5, storage_pool: vms, data_disks: { data: {} } }"},
			[]string{"hdd-encrypted key=data hdd none true", "hdd-raid1-encrypted key=data hdd 1 true on topology.topolvm.io/node w2,w3", "any-disk key= hdd mixed true"},
			[]string{"data* on w1,w2,w3", "plugin on w1,w2,w3"},
		},
		"a key on mirrored storage alone": {
			[]string{"w1: { host: h5, storage_pool: vms, data_disks: { data: {} } }"},
			[]string{"hdd-raid1-encrypted key=data hdd 1 true", "any-disk key= hdd 1 true"},
			[]string{"data* on w1", "plugin on w1"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := newProject(t, c.nodes...)
			sync(t, root)
			if got := classLines(t, root); !slices.Equal(got, c.classes) {
				t.Errorf("classes\n%q, want\n%q", got, c.classes)
			}
			if got := lvmdLines(t, root); !slices.Equal(got, c.lvmds) {
				t.Errorf("lvmds\n%q, want\n%q", got, c.lvmds)
			}
		})
	}
}

func TestStorageThatCantBeNamedIsRefusedAndNothingIsPlanned(t *testing.T) {
	const data = "data_disks: { data: {} } }"
	for name, c := range map[string]struct {
		nodes []string
		want  string
	}{
		"a key with two types": {
			[]string{"w1: { host: h1, storage_pool: vms, " + data, "w2: { host: h1, storage_pool: bulk, " + data},
			"the data disk key data has two types: hdd-raid1-encrypted on w2, nvme-encrypted on w1; give those disks different keys, or put them on storage that differs in RAID at most",
		},
		"a key encrypted on one node only": {
			[]string{"w1: { host: h1, storage_pool: vms, " + data, "w2: { host: h1, storage_pool: fast, " + data},
			"the data disk key data has two types: nvme on w2, nvme-encrypted on w1; give those disks different keys, or put them on storage that differs in RAID at most",
		},
		"a type with two keys": {
			[]string{"w1: { host: h1, storage_pool: vms, " + data, "w2: { host: h1, storage_pool: vms, data_disks: { other: {} } }"},
			`the storage type nvme-encrypted has two data disk keys: "data" on w1, "other" on w2; give those disks one key`,
		},
		"a type with two keys, one of them on plain storage too": {
			[]string{"w1: { host: h6, storage_pool: vms, data_disks: { a: {} } }", "w2: { host: h5, storage_pool: vms, data_disks: { a: {} } }", "w3: { host: h1, storage_pool: bulk, data_disks: { b: {} } }"},
			`the storage type hdd-raid1-encrypted has two data disk keys: "a" on w2, "b" on w3; give those disks one key`,
		},
		"a host without storage, after a good node": {
			[]string{"w1: { host: h1, storage_pool: vms, " + data, "w2: { host: h3, storage_pool: vms, " + data},
			"w2: data disk data in pool vms: host h3 has no storage block; add one to topology/hosts/h3.yaml",
		},
		"no such host": {
			[]string{"w1: { host: h9, storage_pool: vms, " + data},
			"w1: data disk data in pool vms: no host file topology/hosts/h9.yaml",
		},
		"no such volume group": {
			[]string{"w1: { host: h1, storage_pool: nope, " + data},
			"w1: data disk data in pool nope: host h1's storage block has no volume group nope; use one of its volume groups, or images",
		},
		"a drive without a type": {
			[]string{"w1: { host: h4, storage_pool: ghost, " + data},
			"w1: data disk data in pool ghost: the drive nvme-z has no type in the hardware.drives of host h4; run autark8s-robot host probe h4 --write --force",
		},
		"an array of two drive types": {
			[]string{"w1: { host: h2, storage_pool: bulk, " + data},
			"w1: data disk data in pool bulk: volume group bulk of host h2 is on drives of different types (hdd, ssd); put it on drives of one type",
		},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := For(newProject(t, c.nodes...), "t")
			if err == nil || err.Error() != c.want || len(p.Changes) != 0 {
				t.Errorf("got %v, changes %v; want %s", err, changes(p), c.want)
			}
		})
	}
}

func TestNamesThatReadAsBooleansAreQuoted(t *testing.T) {
	root := newProject(t, `"on": { host: h1, storage_pool: vms, data_disks: { "no": {} } }`)
	sync(t, root)
	classes, patch := read(t, root, "kubernetes/t/controllers/generated/storage-classes.yaml"), read(t, root, "kubernetes/t/controllers/generated/topolvm-nodes-patch.yaml")
	if !strings.Contains(classes, `topolvm.io/device-class: "no"`) || !strings.Contains(classes, `autark8s.org/storage-encrypted: "true"`) {
		t.Errorf("classes:\n%s", classes)
	}
	if !strings.Contains(patch, `- name: "no"`) || !strings.Contains(patch, `volume-group: "no"`) || strings.Count(patch, `- "on"`) != 2 {
		t.Errorf("patch:\n%s", patch)
	}
}

func TestTheFirstDataDiskListsTopoLVMAndTheLastOneGoneRemovesIt(t *testing.T) {
	root := newProject(t, "w1: { host: h1, storage_pool: vms }")
	base := []string{"create t/cluster-vars.yaml", "create t/lb-pools.yaml", "create settings/observability-vars.yaml", "create t/controllers/generated/kustomization.yaml", "change t/controllers/kustomization.yaml"}
	if p := sync(t, root); !slices.Equal(changes(p), base) || p.RemovesTopoLVM {
		t.Errorf("first: %v", changes(p))
	}
	empty := read(t, root, "kubernetes/t/controllers/generated/kustomization.yaml")
	if !strings.Contains(empty, "resources: []\n") || !strings.Contains(read(t, root, ownFile), "  - ours\n") || !strings.Contains(read(t, root, ownFile), "  - generated\n") {
		t.Errorf("generated:\n%s\nown:\n%s", empty, read(t, root, ownFile))
	}
	if p := sync(t, root); len(p.Changes) != 0 {
		t.Errorf("unchanged: %v", changes(p))
	}

	setNodes(t, root, "w1: { host: h1, storage_pool: vms, data_disks: { data: {} } }")
	want := []string{"change t/controllers/generated/kustomization.yaml", "create t/controllers/generated/storage-classes.yaml", "create t/controllers/generated/topolvm-nodes-patch.yaml"}
	if p := sync(t, root); !slices.Equal(changes(p), want) {
		t.Errorf("a disk added: %v", changes(p))
	}
	listed := read(t, root, "kubernetes/t/controllers/generated/kustomization.yaml")
	for _, entry := range []string{"  - ../../../autark8s/controllers/topolvm\n", "  - storage-classes.yaml\n", "  - path: topolvm-nodes-patch.yaml\n"} {
		if !strings.Contains(listed, entry) {
			t.Errorf("no %q in:\n%s", entry, listed)
		}
	}

	setNodes(t, root, "w1: { host: h1, storage_pool: fast, data_disks: { data: {} } }")
	if p := sync(t, root); !slices.Equal(changes(p), []string{"change t/controllers/generated/storage-classes.yaml"}) {
		t.Errorf("the disk moved: %v", changes(p))
	}

	setNodes(t, root, "w1: { host: h1, storage_pool: vms }")
	want = []string{"change t/controllers/generated/kustomization.yaml", "remove t/controllers/generated/storage-classes.yaml", "remove t/controllers/generated/topolvm-nodes-patch.yaml"}
	if p := sync(t, root); !slices.Equal(changes(p), want) || !p.RemovesTopoLVM {
		t.Errorf("the disk removed: %v, removes TopoLVM %v", changes(p), p.RemovesTopoLVM)
	}
	if p := sync(t, root); len(p.Changes) != 0 || p.RemovesTopoLVM {
		t.Errorf("after the removal: %v", changes(p))
	}
}

func TestForWritesNothing(t *testing.T) {
	root := newProject(t, "w1: { host: h1, storage_pool: vms, data_disks: { data: {} } }")
	before := read(t, root, ownFile)
	if _, err := For(root, "t"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "kubernetes/t/cluster-vars.yaml")); err == nil || read(t, root, ownFile) != before {
		t.Error("a plan wrote to the project")
	}
}

func TestTopoLVMListedByHandIsRefused(t *testing.T) {
	for entry, own := range map[string]string{
		"../../autark8s/controllers/topolvm": "resources:\n  - ../../autark8s/controllers/topolvm\n  - generated\n",
		"topolvm/storage-classes.yaml":       "resources:\n  - ./topolvm/storage-classes.yaml\n",
		"topolvm/topolvm-nodes-patch.yaml":   "resources: []\npatches:\n  - path: topolvm/topolvm-nodes-patch.yaml\n",
	} {
		root := newProject(t, "w1: { host: h1, storage_pool: vms }")
		write(t, root, ownFile, "kind: Kustomization\n"+own)
		if _, err := For(root, "t"); err == nil || !strings.Contains(err.Error(), ownFile) || !strings.Contains(err.Error(), entry) {
			t.Errorf("%s: %v", entry, err)
		}
	}
}

func TestVariablesAndPoolsComeFromTheTopologyAndTheSettings(t *testing.T) {
	root := newProject(t, "w1: { host: h1, storage_pool: vms }")
	sync(t, root)
	if got := read(t, root, "kubernetes/t/lb-pools.yaml"); bytes.Count([]byte(got), []byte("\n")) != 1 || !strings.HasPrefix(got, "# Generated by autark8s cluster sync") {
		t.Errorf("pools on no vSwitch:\n%s", got)
	}
	write(t, root, "topology/vswitches/s.yaml", "name: s\nvlan: 4000\nclusters:\n  t: { addresses: [{ ip: 198.51.100.4, prefix: 31 }, { ip: 198.51.100.2, prefix: 32 }] }\n")
	if p := sync(t, root); !slices.Equal(changes(p), []string{"change t/lb-pools.yaml"}) {
		t.Errorf("blocks added: %v", changes(p))
	}
	type object struct {
		Kind     string
		Metadata metadata
		Data     map[string]string
		Spec     struct {
			Type     string
			Defaults struct {
				IP     string
				Prefix int
			} `yaml:"defaultValues"`
		}
	}
	pools := documents[object](t, read(t, root, "kubernetes/t/lb-pools.yaml"))
	if len(pools) != 2 || pools[0].Metadata.Name != "lb-pool-198-51-100-4-31" || pools[1].Metadata.Name != "lb-pool-198-51-100-2-32" {
		t.Fatalf("pools %+v", pools)
	}
	if p := pools[0]; p.Kind != "ResourceSetInputProvider" || p.Metadata.Namespace != "flux-system" || p.Metadata.Labels["autark8s.org/resourceset"] != "lb-pools" ||
		p.Spec.Type != "Static" || p.Spec.Defaults.IP != "198.51.100.4" || p.Spec.Defaults.Prefix != 31 {
		t.Errorf("pool %+v", p)
	}
	vars := documents[object](t, read(t, root, "kubernetes/t/cluster-vars.yaml"))[0]
	if len(vars.Data) != 2 || vars.Data["CLUSTER_NAME"] != "t" || vars.Data["NODE_CIDR"] != "10.32.7.0/24" || vars.Metadata.Name != "cluster-vars" || vars.Metadata.Namespace != "flux-system" {
		t.Errorf("cluster-vars %+v", vars)
	}
	ingest := documents[object](t, read(t, root, "kubernetes/settings/observability-vars.yaml"))[0]
	if ingest.Data["OBSERVABILITY_REMOTE_URL"] != "https://ingest.example.com/acme" || ingest.Data["OBSERVABILITY_REMOTE_HOST"] != "ingest.example.com" {
		t.Errorf("observability-vars %+v", ingest)
	}
}

func TestAnEditedOrMissingFileIsAChange(t *testing.T) {
	root := newProject(t, "w1: { host: h1, storage_pool: vms }")
	sync(t, root)
	write(t, root, "kubernetes/t/cluster-vars.yaml", read(t, root, "kubernetes/t/cluster-vars.yaml")+"# edited\n")
	os.Remove(filepath.Join(root, "kubernetes/t/lb-pools.yaml"))
	p, err := For(root, "t")
	if err != nil || !slices.Equal(changes(p), []string{"change t/cluster-vars.yaml", "create t/lb-pools.yaml"}) {
		t.Errorf("%v, %v", changes(p), err)
	}
}

func TestAClusterWithoutAKubernetesFolderIsNamed(t *testing.T) {
	root := newProject(t, "w1: { host: h1, storage_pool: vms }")
	os.Remove(filepath.Join(root, ownFile))
	if _, err := For(root, "t"); err == nil || !strings.Contains(err.Error(), ownFile) {
		t.Errorf("got %v", err)
	}
}
