// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology/topologytest"
)

// hosts holds the host files: h1 has volume groups on NVMe (vms, encrypted), on a second NVMe (fast), on a mirror of two HDDs (bulk, encrypted)
// and on an SSD (spin). h2 has an array of an HDD and an SSD. h3 has no storage block. h4 has a volume group on a drive with
// no type. h5's system and vms are on a mirror of two HDDs. h6 has vms on one HDD, encrypted.
const hosts = "testdata/hosts"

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
	write(t, root, "autark8s.yaml", "observability: { ingest: { url: https://ingest.example.com/acme } }\nrepo: { url: \"ssh://git@git.example.com:2222/o/p\" }\ndns: { infra: { zone: infra.example.com } }\n"+leIssuer)
	if err := os.CopyFS(filepath.Join(root, "topology", "hosts"), os.DirFS(hosts)); err != nil {
		t.Fatal(err)
	}
	write(t, root, ownFile, "kind: Kustomization\nresources:\n  - ours\n")
	setNodes(t, root, nodes...)
	return root
}

func setNodes(t *testing.T, root string, nodes ...string) {
	t.Helper()
	setCluster(t, root, "telemetry: { signals: [metrics, logs, audit] }\ncertificates: { issuers: [letsencrypt-dns01] }\n", nodes...)
}

// setCluster gives the cluster t the node lines and the other settings.
func setCluster(t *testing.T, root, settings string, nodes ...string) {
	t.Helper()
	write(t, root, "topology/clusters/t.yaml", topologytest.Cluster(t, "name: t\nid: 7\nnode_pools:\n  workers:\n    role: worker\n    nodes:\n      "+strings.Join(nodes, "\n      ")+"\n"+settings))
}

// forCluster is For of the cluster of the project at root, as it is.
func forCluster(root, cluster string, dns []DNSProvider) (Plan, error) {
	return forChanged(root, cluster, dns, nil)
}

// forChanged is forCluster with the change to the project file, unless it is nil, not saved yet.
func forChanged(root, cluster string, dns []DNSProvider, change func(*model.Settings) error) (Plan, error) {
	p := model.Open(root)
	if change != nil {
		settings, err := p.Settings()
		if err == nil {
			err = change(settings)
		}
		if err != nil {
			return Plan{}, err
		}
	}
	c, err := p.Cluster(cluster)
	if err != nil {
		return Plan{}, err
	}
	used, err := c.Resolve()
	if err != nil {
		return Plan{}, err
	}
	return For(used, dns)
}

// forEdit is forCluster of the cluster t as a command that only edits resolves it, which the rules on the VMs do not stop.
func forEdit(root string) (Plan, error) {
	c, err := model.Open(root).Cluster("t")
	if err != nil {
		return Plan{}, err
	}
	used, err := c.ResolveToEdit()
	if err != nil {
		return Plan{}, err
	}
	return For(used, nil)
}

// setIngest states the ingest, or drops it for the zero value.
func setIngest(to project.Ingest) func(*model.Settings) error {
	return func(s *model.Settings) error {
		if !to.Stated() {
			_, err := s.UnsetIngest()
			return err
		}
		_, err := s.SetIngest(to)
		return err
	}
}

func sync(t *testing.T, root string) Plan {
	t.Helper()
	p, err := forCluster(root, "t", nil)
	if err != nil {
		t.Fatal(err)
	}
	writePlan(t, root, p)
	return p
}

// writePlan writes the plan; a test whose TSIG files already hold every key runs no sops.
func writePlan(t *testing.T, root string, p Plan) {
	t.Helper()
	env, err := tool.For(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Write(context.Background(), env); err != nil {
		t.Fatal(err)
	}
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
			// The nodes of some cases are on two hosts.
			write(t, root, "topology/vswitches/v.yaml", "name: v\nvlan: 4000\nclusters:\n  t: { addresses: [] }\n")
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
	const (
		data         = "data_disks: { data: {} } }"
		twoTypes     = "the data disk key data has two types: "
		differInRAID = "; give those disks different keys, or put them on storage that differs in RAID at most"
	)
	for name, c := range map[string]struct {
		nodes []string
		want  string
	}{
		"a key with two types": {
			[]string{"w1: { host: h1, storage_pool: vms, " + data, "w2: { host: h1, storage_pool: bulk, " + data},
			twoTypes + "hdd-raid1-encrypted on w2, nvme-encrypted on w1" + differInRAID,
		},
		"a key encrypted on one node only": {
			[]string{"w1: { host: h1, storage_pool: vms, " + data, "w2: { host: h1, storage_pool: fast, " + data},
			twoTypes + "nvme on w2, nvme-encrypted on w1" + differInRAID,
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
			"no host file for h9: topology/hosts/h9.yaml",
		},
		"no such volume group": {
			[]string{"w1: { host: h1, storage_pool: nope, " + data},
			"w1: data disk data in pool nope: host h1's storage block has no volume group nope; use one of its volume groups, or images",
		},
		"a drive without a type": {
			[]string{"w1: { host: h4, storage_pool: ghost, " + data},
			"w1: data disk data in pool ghost: the drive nvme-z has no type in the hardware.drives of host h4; run autark8s host pull h4",
		},
		"an array of two drive types": {
			[]string{"w1: { host: h2, storage_pool: bulk, " + data},
			"w1: data disk data in pool bulk: volume group bulk of host h2 is on drives of different types (hdd, ssd); put it on drives of one type",
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := newProject(t, c.nodes...)
			// The nodes of some cases are on two hosts.
			write(t, root, "topology/vswitches/v.yaml", "name: v\nvlan: 4000\nclusters:\n  t: { addresses: [] }\n")
			resolve := func() (Plan, error) { return forCluster(root, "t", nil) }
			// A rule on the VMs refuses these first, so only a command that edits gets this far.
			if name == "a host without storage, after a good node" || name == "no such volume group" {
				resolve = func() (Plan, error) { return forEdit(root) }
			}
			p, err := resolve()
			if err == nil || err.Error() != c.want || len(p.Changes) != 0 {
				t.Errorf("got %v, changes %v; want %s", err, changes(p), c.want)
			}
		})
	}
}

func TestADiskInAPoolItsHostDoesNotHaveIsNotResolved(t *testing.T) {
	root := newProject(t, "w1: { host: h1, storage_pool: vms, data_disks: { data: { storage_pool: nope } } }")
	p, err := forCluster(root, "t", nil)
	want := "topology/clusters/t.yaml: the VM w1 has its data disk data in the storage pool nope, which the host h1 does not have"
	if err == nil || err.Error() != want || len(p.Changes) != 0 {
		t.Errorf("got %v, changes %v; want %s", err, changes(p), want)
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
	base := []string{"create t/cluster-vars.yaml", "create t/lb-pools.yaml", "create t/controllers/generated/kustomization.yaml", "create settings/generated/observability-vars.yaml", "create settings/generated/kustomization.yaml", "create settings/repo-vars.yaml", "change t/controllers/kustomization.yaml"}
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
	if _, err := forCluster(root, "t", nil); err != nil {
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
		if _, err := forCluster(root, "t", nil); err == nil || !strings.Contains(err.Error(), ownFile) || !strings.Contains(err.Error(), entry) {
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
	write(t, root, "topology/vswitches/s.yaml", "name: s\nvlan: 4000\nsubnets: [{ ip: 198.51.100.0, mask: 29, gateway: 198.51.100.1 }]\nclusters:\n  t: { addresses: [{ ip: 198.51.100.4, prefix: 31 }, { ip: 198.51.100.2, prefix: 32 }] }\n")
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
	if len(vars.Data) != 5 || vars.Data["CLUSTER_ISSUER"] != "letsencrypt-dns01" || vars.Data["DNS_DOMAIN"] != "infra.example.com" || vars.Data["ACME_EMAIL"] != "admin@example.com" || vars.Data["CLUSTER_NAME"] != "t" || vars.Data["NODE_CIDR"] != "10.32.7.0/24" || vars.Metadata.Name != "cluster-vars" || vars.Metadata.Namespace != "flux-system" {
		t.Errorf("cluster-vars %+v", vars)
	}
	ingest := documents[object](t, read(t, root, "kubernetes/settings/generated/observability-vars.yaml"))[0]
	if ingest.Data["OBSERVABILITY_REMOTE_URL"] != "https://ingest.example.com/acme" || ingest.Data["OBSERVABILITY_REMOTE_HOST"] != "ingest.example.com" {
		t.Errorf("observability-vars %+v", ingest)
	}
	repo := documents[object](t, read(t, root, RepoVars))[0]
	if repo.Metadata.Name != "repo-vars" || len(repo.Data) != 2 || repo.Data["REPO_SYNC_URL"] != "ssh://git@git.example.com:2222/o/p" || repo.Data["REPO_URL"] != "https://git.example.com/o/p.git" {
		t.Errorf("repo-vars %+v", repo)
	}
}

func TestAnEditedOrMissingFileIsAChange(t *testing.T) {
	root := newProject(t, "w1: { host: h1, storage_pool: vms }")
	sync(t, root)
	write(t, root, "kubernetes/t/cluster-vars.yaml", read(t, root, "kubernetes/t/cluster-vars.yaml")+"# edited\n")
	os.Remove(filepath.Join(root, "kubernetes/t/lb-pools.yaml"))
	p, err := forCluster(root, "t", nil)
	if err != nil || !slices.Equal(changes(p), []string{"change t/cluster-vars.yaml", "create t/lb-pools.yaml"}) {
		t.Errorf("%v, %v", changes(p), err)
	}
}

func TestAClusterWithoutAKubernetesFolderIsNamed(t *testing.T) {
	root := newProject(t, "w1: { host: h1, storage_pool: vms }")
	os.Remove(filepath.Join(root, ownFile))
	if _, err := forCluster(root, "t", nil); err == nil || !strings.Contains(err.Error(), ownFile) {
		t.Errorf("got %v", err)
	}
}

const appsFile = "kubernetes/t/apps/kustomization.yaml"

// withRoots names root.pem, the fixture project's root, in trust.roots, or no root without paths.
func withRoots(t *testing.T, root string, paths ...string) {
	t.Helper()
	settings := "observability: { ingest: { url: https://ingest.example.com/acme } }\nrepo: { url: \"ssh://git@git.example.com:2222/o/p\" }\ndns: { infra: { zone: infra.example.com } }\n" + leIssuer
	if len(paths) > 0 {
		settings += "trust:\n  roots: [" + strings.Join(paths, ", ") + "]\n"
	}
	write(t, root, "autark8s.yaml", settings)
	pem, err := os.ReadFile("../../../fixture-projects/forgejo/trust/fixture-root.pem")
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "trust/root.pem", string(pem))
}

// rootsProject is a synced project with no root, whose cluster t has an apps layer.
func rootsProject(t *testing.T) string {
	t.Helper()
	root := newProject(t, "w1: { host: h1, storage_pool: vms }")
	write(t, root, appsFile, "kind: Kustomization\nresources:\n  - lgtm\n")
	withRoots(t, root)
	sync(t, root)
	return root
}

func TestARootAddsTrustManagerAndItsGoingRemovesIt(t *testing.T) {
	root := rootsProject(t)
	before, ownBefore := read(t, root, appsFile), read(t, root, ownFile)

	withRoots(t, root, "trust/root.pem")
	want := []string{"change t/controllers/generated/kustomization.yaml", "create t/controllers/generated/trust-roots.yaml", "change t/apps/kustomization.yaml", "change t/controllers/kustomization.yaml"}
	if p := sync(t, root); !slices.Equal(changes(p), want) || p.TrustRoots != Create {
		t.Errorf("a root named: %v, %q", changes(p), p.TrustRoots)
	}
	if got := read(t, root, "kubernetes/t/controllers/generated/kustomization.yaml"); !strings.Contains(got, "resources:\n  - ../../../autark8s/controllers/trust-roots\n  - trust-roots.yaml\n") {
		t.Errorf("generated:\n%s", got)
	}
	if got := read(t, root, appsFile); !strings.Contains(got, "components:\n  # Points the apps") || !strings.Contains(got, "  - ../../autark8s/controllers/trust-roots/callers\n") {
		t.Errorf("apps:\n%s", got)
	}
	if got := read(t, root, ownFile); !strings.Contains(got, "components:\n  # Points the controllers") || !strings.Contains(got, "  - ../../autark8s/controllers/trust-roots/callers\n") {
		t.Errorf("controllers:\n%s", got)
	}
	cm := documents[struct {
		Kind     string
		Metadata metadata
		Data     map[string]string
	}](t, read(t, root, "kubernetes/t/controllers/generated/trust-roots.yaml"))[0]
	pem := read(t, root, "trust/root.pem")
	if cm.Kind != "ConfigMap" || cm.Metadata.Name != "project-roots" || cm.Metadata.Namespace != "trust-manager" ||
		cm.Metadata.Annotations["kustomize.toolkit.fluxcd.io/substitute"] != "disabled" || len(cm.Data) != 1 || cm.Data["roots.pem"] != pem {
		t.Errorf("roots %+v", cm)
	}
	if p := sync(t, root); len(p.Changes) != 0 || p.TrustRoots != "" {
		t.Errorf("unchanged: %v, %q", changes(p), p.TrustRoots)
	}

	withRoots(t, root)
	want = []string{"change t/controllers/generated/kustomization.yaml", "remove t/controllers/generated/trust-roots.yaml", "change t/apps/kustomization.yaml", "change t/controllers/kustomization.yaml"}
	if p := sync(t, root); !slices.Equal(changes(p), want) || p.TrustRoots != Remove {
		t.Errorf("the root gone: %v, %q", changes(p), p.TrustRoots)
	}
	if got := read(t, root, appsFile); got != before {
		t.Errorf("apps after the root went:\n%s", got)
	}
	if got := read(t, root, ownFile); got != ownBefore {
		t.Errorf("controllers after the root went:\n%s", got)
	}
	if p := sync(t, root); len(p.Changes) != 0 || p.TrustRoots != "" {
		t.Errorf("after the removal: %v", changes(p))
	}
}

func TestAProjectWithoutARootLeavesTheAppsLayerAlone(t *testing.T) {
	root := rootsProject(t)
	if got := read(t, root, appsFile); got != "kind: Kustomization\nresources:\n  - lgtm\n" {
		t.Errorf("apps:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(root, "kubernetes/t/controllers/generated/trust-roots.yaml")); err == nil {
		t.Error("a roots file without a root")
	}
}

func TestTheRootsFileAndTheCallersLineAreCheckedAgainstTheRoots(t *testing.T) {
	root := rootsProject(t)
	withRoots(t, root, "trust/root.pem")
	sync(t, root)

	write(t, root, appsFile, "kind: Kustomization\nresources:\n  - lgtm\n")
	write(t, root, ownFile, "kind: Kustomization\nresources:\n  - ours\n  - generated\n")
	write(t, root, "trust/root.pem", read(t, root, "trust/root.pem")+read(t, root, "trust/root.pem"))
	p, err := forCluster(root, "t", nil)
	if want := []string{"change t/controllers/generated/trust-roots.yaml", "change t/apps/kustomization.yaml", "change t/controllers/kustomization.yaml"}; err != nil || !slices.Equal(changes(p), want) || p.TrustRoots != "" {
		t.Errorf("%v, %v", changes(p), err)
	}
}

func TestACallersLineAlreadyThereIsKeptAndRemovedWithTheRoot(t *testing.T) {
	root := rootsProject(t)
	own := "kind: Kustomization\nresources:\n  - lgtm\ncomponents:\n  - ../../autark8s/controllers/trust-roots/callers/\n"
	write(t, root, appsFile, own)
	withRoots(t, root, "trust/root.pem")
	if p := sync(t, root); slices.Contains(changes(p), "change t/apps/kustomization.yaml") {
		t.Errorf("%v", changes(p))
	}
	if read(t, root, appsFile) != own {
		t.Errorf("apps:\n%s", read(t, root, appsFile))
	}
	withRoots(t, root)
	sync(t, root)
	if got := read(t, root, appsFile); got != "kind: Kustomization\nresources:\n  - lgtm\n" {
		t.Errorf("apps after the root went:\n%s", got)
	}
}

func TestAClusterWithoutAnAppsLayerGetsTheRootsAlone(t *testing.T) {
	root := newProject(t, "w1: { host: h1, storage_pool: vms }")
	withRoots(t, root, "trust/root.pem")
	if p := sync(t, root); !slices.Contains(changes(p), "create t/controllers/generated/trust-roots.yaml") || slices.Contains(changes(p), "change t/apps/kustomization.yaml") {
		t.Errorf("%v", changes(p))
	}
}

func TestABadRootIsRefusedAndNothingIsPlanned(t *testing.T) {
	root := rootsProject(t)
	withRoots(t, root, "trust/gone.pem")
	p, err := forCluster(root, "t", nil)
	if err == nil || err.Error() != "trust/gone.pem: trust.roots names it, but there is no such file" || len(p.Changes) != 0 {
		t.Errorf("%v, %v", err, changes(p))
	}
}

func TestTheControllersLayerKeepsItsCommentsAndOrderAroundTheCallersLine(t *testing.T) {
	root := rootsProject(t)
	own := "# Ours.\nkind: Kustomization\nresources:\n  # The first.\n  - ours\n  - generated\ncomponents:\n  # Our own component.\n  - mine\npatches:\n  - path: p.yaml\n"
	write(t, root, ownFile, own)
	withRoots(t, root, "trust/root.pem")
	sync(t, root)
	want := "# Ours.\nkind: Kustomization\nresources:\n  # The first.\n  - ours\n  - generated\ncomponents:\n  # Our own component.\n  - mine\n" +
		"  # Points the controllers at the trusted roots' bundle while autark8s.yaml names a root, written by `autark8s cluster sync`.\n" +
		"  - ../../autark8s/controllers/trust-roots/callers\npatches:\n  - path: p.yaml\n"
	if got := read(t, root, ownFile); got != want {
		t.Errorf("controllers:\n%s", got)
	}
	withRoots(t, root)
	sync(t, root)
	if got := read(t, root, ownFile); got != own {
		t.Errorf("controllers after the root went:\n%s", got)
	}
}

func TestANewClusterWithARootChangesItsControllersFileOnce(t *testing.T) {
	root := newProject(t, "w1: { host: h1, storage_pool: vms }")
	withRoots(t, root, "trust/root.pem")
	p := sync(t, root)
	if n := slices.Index(changes(p), "change t/controllers/kustomization.yaml"); n != len(p.Changes)-1 {
		t.Errorf("%v", changes(p))
	}
	got := read(t, root, ownFile)
	if !strings.Contains(got, "  - generated\n") || !strings.Contains(got, "  - ../../autark8s/controllers/trust-roots/callers\n") {
		t.Errorf("controllers:\n%s", got)
	}
}
