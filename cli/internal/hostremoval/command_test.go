// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremoval_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/hostremoval"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// removalProject is a project with the hosts atlas, borealis and castor, and the clusters ci and obs with VMs on atlas,
// built with the real OpenTofu in a root that has a module per host and in it one per VM, as a cluster's root does.
type removalProject struct{ root string }

// answering is the file a test puts in a project whose host answers.
const answering = "answers"

// TestMain puts stubs of findmnt and sops first on PATH for every test, so that the tests can run at once, and has a host
// answer when its project says so.
func TestMain(m *testing.M) { os.Exit(runTests(m)) }

func runTests(m *testing.M) int {
	dir, err := os.MkdirTemp("", "hostremoval.")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	for name, script := range map[string]string{
		"findmnt": "#!/bin/sh\necho tmpfs\n",
		"sops":    "#!/bin/sh\nprintf stub-passphrase-of-a-test\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			panic(err)
		}
	}
	os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	os.Setenv("XDG_RUNTIME_DIR", dir)
	hostremoval.Answers = func(_ context.Context, env tool.Env, _ string) (bool, error) {
		_, err := os.Stat(filepath.Join(env.Root(), answering))
		return err == nil, nil
	}
	builtOnce.dir = filepath.Join(dir, "built")
	return m.Run()
}

// builtOnce is the project every test starts from a copy of: OpenTofu derives a key for each state it reads, which takes a third of a second.
var builtOnce struct {
	sync.Once
	dir string
}

const (
	ciFile = `# The CI cluster.
name: ci
id: 2
# Every host the cluster may run VMs on.
hosts: [atlas, borealis]
node_pools:
  controlplane:
    role: controlplane
    nodes:
      cp-1: { host: atlas, vcpu: 2, cpu_pool: exclusive, memory_mib: 4096, storage_pool: vms, system_disk_gib: 20, ip_last_octet: 10 }
  services:
    role: worker
    nodes:
      # The registry's cache is on this one.
      worker-1:
        host: atlas
        vcpu: 4
        cpu_pool: shared
        memory_mib: 8192
        storage_pool: vms
        system_disk_gib: 20
        data_disks: { ssd: { gib: 100, storage_pool: data } }
        ip_last_octet: 21
  runners:
    role: worker
    nodes:
      worker-2: { host: borealis, vcpu: 4, cpu_pool: shared, memory_mib: 8192, storage_pool: vms, system_disk_gib: 20, ip_last_octet: 22 }
`
	obsFile = `name: obs
id: 1
hosts: [atlas, castor]
node_pools:
  controlplane:
    role: controlplane
    nodes:
      obs-cp-1: { host: castor, vcpu: 2, cpu_pool: shared, memory_mib: 4096, storage_pool: vms, system_disk_gib: 20, ip_last_octet: 10 }
  workers:
    role: worker
    nodes:
      worker-1: { host: atlas, vcpu: 2, cpu_pool: shared, memory_mib: 4096, storage_pool: vms, system_disk_gib: 20, ip_last_octet: 21 }
`
	removalRoot = `terraform {
  backend "local" {}
}
variable "build_dir" { type = string }
locals {
  file = yamldecode(file("${path.module}/../../../topology/clusters/${basename(abspath(path.module))}.yaml"))
  vms  = merge([for p in values(try(local.file.node_pools, {})) : p.nodes]...)
}
module "host" {
  source   = "./host"
  for_each = toset([for vm in values(local.vms) : vm.host])
  vms      = { for name, vm in local.vms : name => vm if vm.host == each.key }
}
`
	removalHost = `variable "vms" { type = any }
resource "terraform_data" "out" {}
module "vm" {
  source   = "./vm"
  for_each = var.vms
  disks    = keys(try(each.value.data_disks, {}))
}
`
	removalVM = `variable "disks" { type = list(string) }
resource "terraform_data" "system" {}
resource "terraform_data" "data" { for_each = toset(var.disks) }
`
)

func removalHostFile(name, address string, memory int, pools string) string {
	return fmt.Sprintf(`name: %s
region: fsn1.hetzner
address: %s
libvirt_uri: qemu+ssh://root@%s/system
reserve_mib: 2048
hardware:
  memory_mib: %d
  drives: [{ id: a, type: nvme, capacity_gib: 500 }, { id: b, type: ssd, capacity_gib: 300 }]
cpus: { exclusive: [0, 1], shared: [2, 3, 4, 5] }
storage:
  system: { on: a, boot_gib: 1, root_gib: 50 }
  volume_groups: { %s }
`, name, address, address, memory, pools)
}

func newRemovalProject(t *testing.T) *removalProject {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("findmnt is Linux's")
	}
	for _, name := range []string{"tofu", "yq"} {
		if _, err := exec.LookPath(name); err != nil {
			if os.Getenv("CI") != "" {
				t.Fatal(name + " is not on PATH, and CI runs these tests")
			}
			t.Skip(name + " is not on PATH")
		}
	}
	builtOnce.Do(func() { build(t, &removalProject{root: builtOnce.dir}) })
	p := &removalProject{root: t.TempDir()}
	if err := os.CopyFS(p.root, os.DirFS(builtOnce.dir)); err != nil {
		t.Fatal(err)
	}
	return p
}

func build(t *testing.T, p *removalProject) {
	t.Helper()
	both := "vms: { on: a }, data: { on: b }"
	p.write(t, "autark8s.yaml", "{}\n")
	p.write(t, "topology/hosts/atlas.yaml", removalHostFile("atlas", "203.0.113.11", 65536, both))
	p.write(t, "topology/hosts/borealis.yaml", removalHostFile("borealis", "203.0.113.12", 65536, both))
	p.write(t, "topology/hosts/castor.yaml", removalHostFile("castor", "203.0.113.13", 16384, "vms: { on: a }"))
	for _, h := range []string{"atlas", "borealis", "castor"} {
		p.write(t, "ansible/inventory/host_vars/"+h+".sops.yaml", "luks_passphrase: ENC[x]\n")
	}
	for name, file := range map[string]string{"ci": ciFile, "obs": obsFile} {
		p.write(t, "topology/clusters/"+name+".yaml", file)
		dir := "tofu/clusters/" + name + "/"
		p.write(t, dir+"state.sops.yaml", "passphrase: ENC[x]\n")
		p.write(t, dir+"main.tf", removalRoot)
		p.write(t, dir+"host/main.tf", removalHost)
		p.write(t, dir+"host/vm/main.tf", removalVM)
	}
	for _, name := range []string{"ci", "obs"} {
		p.tofu(t, name, "init", "-input=false")
		p.tofu(t, name, "apply", "-input=false", "-auto-approve")
	}
}

func (p *removalProject) write(t *testing.T, rel, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(p.root, rel)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.root, rel), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// replace changes old to new in a file of the project.
func (p *removalProject) replace(t *testing.T, rel, old, new string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(p.root, rel))
	if err != nil || !strings.Contains(string(raw), old) {
		t.Fatalf("%s does not hold %q: %v", rel, old, err)
	}
	p.write(t, rel, strings.Replace(string(raw), old, new, 1))
}

func (p *removalProject) tofu(t *testing.T, cluster string, args ...string) string {
	t.Helper()
	root, err := tofu.OpenCluster(context.Background(), tool.Plain(p.root), cluster)
	if err != nil {
		t.Fatal(err)
	}
	cmd := root.Command(context.Background(), args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("tofu %v: %v\n%s", args, err, stderr.String())
	}
	return string(out)
}

// held lists the addresses a cluster's state holds.
func (p *removalProject) held(t *testing.T, cluster string) []string {
	t.Helper()
	return strings.Fields(p.tofu(t, cluster, "state", "list"))
}

// planned lists what OpenTofu would do to a cluster, as "create <address>".
func (p *removalProject) planned(t *testing.T, cluster string) []string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "plan")
	p.tofu(t, cluster, "plan", "-input=false", "-out="+file)
	var plan struct {
		Changes []struct {
			Address string
			Change  struct{ Actions []string }
		} `json:"resource_changes"`
	}
	if err := json.Unmarshal([]byte(p.tofu(t, cluster, "show", "-json", file)), &plan); err != nil {
		t.Fatal(err)
	}
	var changes []string
	for _, c := range plan.Changes {
		if action := strings.Join(c.Change.Actions, "+"); action != "no-op" {
			changes = append(changes, action+" "+c.Address)
		}
	}
	slices.Sort(changes)
	return changes
}

// files are the project's files and their content, without OpenTofu's own folder and backups.
func (p *removalProject) files(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(p.root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".terraform" {
				return filepath.SkipDir
			}
			return nil
		}
		raw, err := os.ReadFile(path)
		if rel, _ := filepath.Rel(p.root, path); !strings.HasSuffix(rel, ".backup") {
			files[rel] = string(raw)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// remove runs host remove atlas with args, and returns what it printed.
func (p *removalProject) remove(ctx context.Context, in io.Reader, out io.Writer, args ...string) error {
	c := cmd.New("test")
	c.SetIn(in)
	c.SetOut(out)
	c.SetErr(out)
	c.SetArgs(append([]string{"--project", p.root, "host", "remove", "atlas"}, args...))
	return c.ExecuteContext(ctx)
}

func (p *removalProject) mustRemove(t *testing.T, in io.Reader, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if err := p.remove(context.Background(), in, &out, args...); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	return out.String()
}

// changesNothing runs host remove atlas and returns its output and error, failing the test when a file changed.
func (p *removalProject) changesNothing(t *testing.T, in io.Reader, args ...string) (string, error) {
	t.Helper()
	before := p.files(t)
	var out bytes.Buffer
	err := p.remove(context.Background(), in, &out, args...)
	after := p.files(t)
	for rel := range maps.Keys(before) {
		if after[rel] != before[rel] {
			t.Errorf("%v changed %s", args, rel)
		}
	}
	if len(after) != len(before) {
		t.Errorf("%v left %d files, of %d", args, len(after), len(before))
	}
	return out.String(), err
}

// everyChoice decides the three VMs of atlas.
var everyChoice = []string{"--move", "ci/cp-1=borealis", "--destroy", "ci/worker-1", "--move", "obs/worker-1=borealis"}

// ciChoices decides the two VMs of atlas that ci's file has.
var ciChoices = []string{"--move", "ci/cp-1=borealis", "--destroy", "ci/worker-1"}

// moveObsByHand moves obs's VM off atlas, and atlas out of its hosts, in the file only.
func moveObsByHand(t *testing.T, p *removalProject) {
	t.Helper()
	p.replace(t, "topology/clusters/obs.yaml", "hosts: [atlas, castor]", "hosts: [castor, borealis]")
	p.replace(t, "topology/clusters/obs.yaml", "worker-1: { host: atlas", "worker-1: { host: borealis")
}

// dropObsByHand takes obs's VM on atlas, and atlas, out of the file only.
func dropObsByHand(t *testing.T, p *removalProject) {
	t.Helper()
	p.replace(t, "topology/clusters/obs.yaml", "hosts: [atlas, castor]", "hosts: [castor]")
	p.replace(t, "topology/clusters/obs.yaml", obsFile[strings.Index(obsFile, "  workers:"):], "")
}

func TestHostRemoveForgetsAHostThatAClustersFileNoLongerNames(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		byHand func(*testing.T, *removalProject)
		plan   []string
	}{
		"taken out": {dropObsByHand, nil},
		"its VMs moved": {moveObsByHand, []string{
			`create module.host["borealis"].module.vm["worker-1"].terraform_data.system`,
			`create module.host["borealis"].terraform_data.out`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newRemovalProject(t)
			c.byHand(t, p)
			obs := p.files(t)["topology/clusters/obs.yaml"]
			out := p.mustRemove(t, strings.NewReader(""), append([]string{"--apply"}, ciChoices...)...)
			if want := "obs:\n  would remove atlas from the OpenTofu state: 2 objects\nwould delete "; !strings.Contains(out, want) {
				t.Errorf("the output lacks %q:\n%s", want, out)
			}
			if !strings.HasSuffix(out, "then run `autark8s cluster sync ci`\nthen run `autark8s cluster sync obs`\n") {
				t.Errorf("it does not end with both syncs:\n%s", out)
			}
			p.wantRemoved(t)
			if now := p.files(t)["topology/clusters/obs.yaml"]; now != obs {
				t.Errorf("obs's file changed:\n%s", now)
			}
			if got := p.planned(t, "obs"); !slices.Equal(got, c.plan) {
				t.Errorf("OpenTofu plans %q for obs, want %q", got, c.plan)
			}
		})
	}
}

func TestHostRemoveSaysNothingOfAClusterThatHasNothingOnTheHost(t *testing.T) {
	t.Parallel()
	p := newRemovalProject(t)
	dropObsByHand(t, p)
	if err := os.Remove(filepath.Join(p.root, "tofu/clusters/obs/terraform.tfstate")); err != nil {
		t.Fatal(err)
	}
	if out := p.mustRemove(t, strings.NewReader(""), append([]string{"--apply"}, ciChoices...)...); strings.Contains(out, "obs") {
		t.Errorf("it speaks of obs, which was never built:\n%s", out)
	}
}

func (p *removalProject) nodes(t *testing.T, cluster string) (hosts []string, nodes map[string]string) {
	t.Helper()
	c, err := topology.ReadCluster(p.root, cluster)
	if err != nil {
		t.Fatal(err)
	}
	nodes = map[string]string{}
	for _, n := range c.Nodes {
		nodes[n.Name] = n.Host
	}
	return c.Hosts, nodes
}

func (p *removalProject) wantNodes(t *testing.T, cluster string, hosts []string, nodes map[string]string) {
	t.Helper()
	gotHosts, gotNodes := p.nodes(t, cluster)
	if !slices.Equal(gotHosts, hosts) || !maps.Equal(gotNodes, nodes) {
		t.Errorf("%s is on %v with %v, want %v with %v", cluster, gotHosts, gotNodes, hosts, nodes)
	}
}

func TestHostRemoveAsksForEachVMWithoutADecision(t *testing.T) {
	t.Parallel()
	p := newRemovalProject(t)
	in := interact.AsTerminal(strings.NewReader("nowhere\natlas\n--destroy\ncastor\ny\n"))
	out := p.mustRemove(t, in, "--move", "ci/cp-1=borealis")
	for _, want := range []string{
		"where does ci/worker-1 go: borealis, castor, or --destroy to drop it: ",
		"ci/worker-1 can't move to nowhere: the project has no such host\n",
		"ci/worker-1 can't move to atlas: that is the host being removed\n",
		"where does obs/worker-1 go: ",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "where does ci/cp-1 go") {
		t.Errorf("it asked for a VM that --move names:\n%s", out)
	}
	p.wantNodes(t, "ci", []string{"borealis"}, map[string]string{"cp-1": "borealis", "worker-2": "borealis"})
	p.wantNodes(t, "obs", []string{"castor"}, map[string]string{"obs-cp-1": "castor", "worker-1": "castor"})
}

func TestHostRemoveWithoutATerminalListsTheVMsWithoutADecision(t *testing.T) {
	t.Parallel()
	p := newRemovalProject(t)
	_, err := p.changesNothing(t, strings.NewReader(""), "--apply", "--destroy", "ci/worker-1")
	want := "missing --move ci/cp-1=<host> or --destroy ci/cp-1, --move obs/worker-1=<host> or --destroy obs/worker-1"
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

const shownRemoval = `ci:
  ci/cp-1 moves to borealis, with new, empty disks
  ci/worker-1 is dropped
  lost: cp-1's system disk on atlas
  lost: worker-1's system disk on atlas
  lost: worker-1's data disk ` + "`ssd`" + ` on atlas
  would remove atlas from the OpenTofu state: 4 objects
  would change topology/clusters/ci.yaml
obs:
  obs/worker-1 moves to borealis, with new, empty disks
  lost: worker-1's system disk on atlas
  would remove atlas from the OpenTofu state: 2 objects
  would change topology/clusters/obs.yaml
would delete ansible/inventory/host_vars/atlas.sops.yaml
would delete topology/hosts/atlas.yaml
atlas does not answer at 203.0.113.11. Go on only if the server is off for good: if it starts again, its old VMs run beside the new ones with the same names and addresses, an old control plane can split its cluster, and ` + "`cluster sync`" + ` does not see it. Never start it or unlock its disks again
`

func TestHostRemoveShowsEverythingAndChangesNothingWithoutAYes(t *testing.T) {
	t.Parallel()
	p := newRemovalProject(t)
	for name, c := range map[string]struct {
		in   io.Reader
		tail string
	}{
		"a no":        {interact.AsTerminal(strings.NewReader("n\n")), "is atlas off for good, and may it leave the project? [y/N] nothing changed\n"},
		"no terminal": {strings.NewReader(""), "dry run: nothing changed; pass --apply to make the change\n"},
	} {
		out, err := p.changesNothing(t, c.in, everyChoice...)
		if err != nil || out != shownRemoval+c.tail {
			t.Errorf("%s: %v\n%s\nwant\n%s", name, err, out, shownRemoval+c.tail)
		}
	}
}

func TestHostRemoveRefusesAndChangesNothing(t *testing.T) {
	t.Parallel()
	rest := []string{"--destroy", "ci/worker-1", "--destroy", "obs/worker-1"}
	noRoom := func(line string) string {
		return "there is no room for these moves:\n  " + line + "\nmove a VM elsewhere, or drop it; `autark8s host capacity` shows what each host has"
	}
	for name, c := range map[string]struct {
		change func(t *testing.T, p *removalProject)
		args   []string
		want   string
	}{
		"a host the project lacks": {nil, append([]string{"--move", "ci/cp-1=delos"}, rest...), "ci/cp-1 can't move to delos: the project has no such host"},
		"the host itself":          {nil, append([]string{"--move", "ci/cp-1=atlas"}, rest...), "ci/cp-1 can't move to atlas: that is the host being removed"},
		"two moves of one name":    {nil, []string{"--destroy", "ci/cp-1", "--move", "ci/worker-1=borealis", "--move", "obs/worker-1=borealis"}, "obs/worker-1 can't move to borealis: it would be there beside ci/worker-1, and a host can't have two VMs of one name"},
		"a VM of the same name there": {func(t *testing.T, p *removalProject) { p.replace(t, "topology/clusters/obs.yaml", "obs-cp-1", "cp-1") },
			append([]string{"--move", "ci/cp-1=castor"}, rest...), "ci/cp-1 can't move to castor: it would be there beside obs/cp-1, and a host can't have two VMs of one name"},
		"a VM on a live host": {nil, append([]string{"--destroy", "ci/cp-1", "--destroy", "ci/worker-2"}, rest...), "ci/worker-2 is on borealis, not on atlas"},
		"no memory": {func(t *testing.T, p *removalProject) {
			p.replace(t, "topology/hosts/castor.yaml", "memory_mib: 16384", "memory_mib: 9000")
		},
			append([]string{"--move", "ci/cp-1=castor"}, rest...), noRoom("castor: memory would be over by 1240 MiB")},
		"no exclusive CPUs": {func(t *testing.T, p *removalProject) {
			p.replace(t, "topology/hosts/castor.yaml", "exclusive: [0, 1]", "exclusive: [0]")
		},
			append([]string{"--move", "ci/cp-1=castor"}, rest...), noRoom("castor: exclusive CPUs would be over by 1")},
		"no space in a pool": {func(t *testing.T, p *removalProject) {
			p.replace(t, "topology/hosts/castor.yaml", "capacity_gib: 500", "capacity_gib: 80")
		},
			append([]string{"--move", "ci/cp-1=castor"}, rest...), noRoom("castor: the storage pool vms would be over by 12 GiB")},
		"no such pool": {nil, []string{"--destroy", "ci/cp-1", "--move", "ci/worker-1=castor", "--destroy", "obs/worker-1"},
			noRoom("castor: it has no storage pool data, which ci/worker-1 uses")},
		"a state that can't be read": {func(t *testing.T, p *removalProject) { p.write(t, "tofu/clusters/obs/terraform.tfstate", "garbage") },
			everyChoice, "obs: "},
		"the state of a cluster that doesn't name the host can't be read": {func(t *testing.T, p *removalProject) {
			dropObsByHand(t, p)
			p.write(t, "tofu/clusters/obs/terraform.tfstate", "garbage")
		}, ciChoices, "obs: "},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newRemovalProject(t)
			if c.change != nil {
				c.change(t, p)
			}
			_, err := p.changesNothing(t, strings.NewReader(""), append([]string{"--apply"}, c.args...)...)
			if err == nil || (err.Error() != c.want && !(strings.HasSuffix(c.want, ": ") && strings.HasPrefix(err.Error(), c.want))) {
				t.Errorf("got  %v\nwant %s", err, c.want)
			}
		})
	}
}

func TestHostRemoveRefusesAHostThatAnswersAndHasVMs(t *testing.T) {
	t.Parallel()
	p := newRemovalProject(t)
	p.write(t, answering, "")
	want := " answers at 203.0.113.11 and has VMs: "
	if _, err := p.changesNothing(t, strings.NewReader(""), append([]string{"--apply"}, everyChoice...)...); err == nil || !strings.Contains(err.Error(), want+"ci/cp-1, ci/worker-1, obs/worker-1\n") {
		t.Errorf("with VMs in the files: %v", err)
	}
	// The files have moved the VMs, and no sync has: they still run there.
	for _, c := range []string{"ci", "obs"} {
		file := "topology/clusters/" + c + ".yaml"
		raw, err := os.ReadFile(filepath.Join(p.root, file))
		if err != nil {
			t.Fatal(err)
		}
		p.write(t, file, strings.ReplaceAll(string(raw), "host: atlas", "host: borealis"))
	}
	if _, err := p.changesNothing(t, strings.NewReader(""), "--apply"); err == nil || !strings.Contains(err.Error(), want+"ci/cp-1, ci/worker-1, obs/worker-1\n") {
		t.Errorf("with VMs in the states only: %v", err)
	}
}

func TestHostRemoveTakesOutARetiredHostThatAnswers(t *testing.T) {
	t.Parallel()
	p := newRemovalProject(t)
	for _, c := range []string{"ci", "obs"} {
		file := "topology/clusters/" + c + ".yaml"
		raw, err := os.ReadFile(filepath.Join(p.root, file))
		if err != nil {
			t.Fatal(err)
		}
		p.write(t, file, strings.ReplaceAll(string(raw), "host: atlas", "host: borealis"))
		p.tofu(t, c, "apply", "-input=false", "-auto-approve")
	}
	p.write(t, answering, "")
	out := p.mustRemove(t, interact.AsTerminal(strings.NewReader("y\n")))
	if !strings.Contains(out, "take atlas out of the project? [y/N] ") || strings.Contains(out, "off for good") {
		t.Errorf("it does not ask as for a host without VMs:\n%s", out)
	}
	p.wantRemoved(t)
}

// wantRemoved fails unless atlas is in no cluster's hosts, state or plan, and its own files are gone, the others' kept.
func (p *removalProject) wantRemoved(t *testing.T) {
	t.Helper()
	for _, c := range []string{"ci", "obs"} {
		hosts, nodes := p.nodes(t, c)
		if slices.Contains(hosts, "atlas") || slices.Contains(slices.Collect(maps.Values(nodes)), "atlas") {
			t.Errorf("%s still names atlas: %v, %v", c, hosts, nodes)
		}
		if held := strings.Join(p.held(t, c), "\n"); strings.Contains(held, "atlas") {
			t.Errorf("%s's state still holds atlas:\n%s", c, held)
		}
	}
	for _, dir := range []string{"topology/hosts/%s.yaml", "ansible/inventory/host_vars/%s.sops.yaml"} {
		for host, want := range map[string]bool{"atlas": false, "borealis": true, "castor": true} {
			_, err := os.Stat(filepath.Join(p.root, fmt.Sprintf(dir, host)))
			if there := err == nil; there != want {
				t.Errorf("%s: there is %t, want %t", fmt.Sprintf(dir, host), there, want)
			}
		}
	}
}

func TestHostRemoveDropsAClustersLastControlPlaneAndSaysSo(t *testing.T) {
	t.Parallel()
	p := newRemovalProject(t)
	out := p.mustRemove(t, strings.NewReader(""), "--apply", "--destroy", "ci/cp-1", "--move", "ci/worker-1=borealis", "--destroy", "obs/worker-1")
	if want := "  ci has no control plane left: it can't be synced until topology/clusters/ci.yaml has one again\n"; strings.Count(out, "has no control plane left") != 1 || !strings.Contains(out, want) {
		t.Errorf("the output does not say it once, of ci:\n%s", out)
	}
	if !strings.HasSuffix(out, "commit these files\nthen run `autark8s cluster sync obs`\n") {
		t.Errorf("the next steps are not obs's sync alone:\n%s", out)
	}
	p.wantNodes(t, "ci", []string{"borealis"}, map[string]string{"worker-1": "borealis", "worker-2": "borealis"})
}

// cutAfter cancels a run once it has said it did n steps.
type cutAfter struct {
	n      int
	cancel context.CancelFunc
	said   bytes.Buffer
}

func (c *cutAfter) Write(b []byte) (int, error) {
	for _, step := range []string{"removed ", "changed ", "deleted "} {
		if bytes.HasPrefix(b, []byte(step)) {
			if c.n--; c.n == 0 {
				c.cancel()
			}
		}
	}
	return c.said.Write(b)
}

func TestHostRemoveCutAfterAnyStepIsFinishedByTheSameCommand(t *testing.T) {
	t.Parallel()
	finishesAfterEachCut(t, func(*testing.T, *removalProject) {}, everyChoice, []string{
		"removed atlas from ci's OpenTofu state: 4 objects", "changed topology/clusters/ci.yaml",
		"removed atlas from obs's OpenTofu state: 2 objects", "changed topology/clusters/obs.yaml",
		"deleted ansible/inventory/host_vars/atlas.sops.yaml", "deleted topology/hosts/atlas.yaml",
	}, 1, 3)
}

func TestHostRemoveCutWithAClusterWhoseFileWasEditedByHandIsFinishedToo(t *testing.T) {
	t.Parallel()
	finishesAfterEachCut(t, moveObsByHand, ciChoices, []string{
		"removed atlas from ci's OpenTofu state: 4 objects", "changed topology/clusters/ci.yaml",
		"removed atlas from obs's OpenTofu state: 2 objects",
		"deleted ansible/inventory/host_vars/atlas.sops.yaml", "deleted topology/hosts/atlas.yaml",
	}, 1)
}

// finishesAfterEachCut cuts a removal after each of its steps but the last, and fails unless the same command then takes
// the rest. unheld are the cuts that leave a cluster whose file has VMs on atlas and whose state has none.
func finishesAfterEachCut(t *testing.T, prepare func(*testing.T, *removalProject), choices, steps []string, unheld ...int) {
	t.Helper()
	args := append([]string{"--apply"}, choices...)
	for cut := 1; cut < len(steps); cut++ {
		t.Run("after: "+steps[cut-1], func(t *testing.T) {
			t.Parallel()
			p := newRemovalProject(t)
			prepare(t, p)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			out := &cutAfter{n: cut, cancel: cancel}
			if err := p.remove(ctx, strings.NewReader(""), out, args...); !errors.Is(err, context.Canceled) {
				t.Fatalf("the cut run ended with %v\n%s", err, out.said.String())
			}
			said := out.said.String()
			if !strings.Contains(said, strings.Join(steps[:cut], "\n")+"\n") || strings.Contains(said, steps[cut]) ||
				!strings.HasSuffix(said, "atlas is not removed yet: run the same command again, and it finishes\n") {
				t.Fatalf("the cut run said\n%s", said)
			}
			again := p.mustRemove(t, strings.NewReader(""), args...)
			if !strings.Contains(again, strings.Join(steps[cut:], "\n")+"\n") || strings.Contains(again, steps[cut-1]+"\n") {
				t.Errorf("the second run said\n%s", again)
			}
			if held := "holds nothing on atlas: an earlier run took it out"; strings.Contains(again, held) != slices.Contains(unheld, cut) {
				t.Errorf("a state without the host's VMs is passed over, or named without need:\n%s", again)
			}
			p.wantRemoved(t)
			p.wantNodes(t, "ci", []string{"borealis"}, map[string]string{"cp-1": "borealis", "worker-2": "borealis"})
			p.wantNodes(t, "obs", []string{"castor", "borealis"}, map[string]string{"obs-cp-1": "castor", "worker-1": "borealis"})
			for cluster, want := range map[string][]string{
				"ci": {`create module.host["borealis"].module.vm["cp-1"].terraform_data.system`},
				"obs": {`create module.host["borealis"].module.vm["worker-1"].terraform_data.system`,
					`create module.host["borealis"].terraform_data.out`},
			} {
				if got := p.planned(t, cluster); !slices.Equal(got, want) {
					t.Errorf("%s: OpenTofu plans %q, want %q", cluster, got, want)
				}
			}
		})
	}
}

func TestHostRemoveSaysThatAStateIsEmpty(t *testing.T) {
	t.Parallel()
	p := newRemovalProject(t)
	if err := os.Remove(filepath.Join(p.root, "tofu/clusters/ci/terraform.tfstate")); err != nil {
		t.Fatal(err)
	}
	out, err := p.changesNothing(t, strings.NewReader(""), everyChoice...)
	if err != nil || !strings.Contains(out, "  the OpenTofu state is empty: the cluster was never built, or this is not its state\n  would change topology/clusters/ci.yaml\n") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestHostRemoveCompletesHostsAndTheirVMs(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	p := &removalProject{root: root}
	p.write(t, "autark8s.yaml", "{}\n")
	for _, h := range []string{"atlas", "borealis", "castor"} {
		p.write(t, "topology/hosts/"+h+".yaml", "{}\n")
	}
	p.write(t, "topology/clusters/ci.yaml", ciFile)
	p.write(t, "topology/clusters/obs.yaml", obsFile)
	const noFiles, noSpace = ":4", ":6"
	for _, c := range []struct {
		line []string
		want []string
	}{
		{[]string{""}, []string{"atlas", "borealis", "castor", noFiles}},
		{[]string{"atlas", "--destroy", ""}, []string{"ci/cp-1", "ci/worker-1", "obs/worker-1", noFiles}},
		{[]string{"atlas", "--move", ""}, []string{"ci/cp-1=", "ci/worker-1=", "obs/worker-1=", noSpace}},
		{[]string{"castor", "--move", "o"}, []string{"obs/obs-cp-1=", noSpace}},
		{[]string{"atlas", "--move", "ci/cp-1="}, []string{"ci/cp-1=borealis", "ci/cp-1=castor", noFiles}},
		{[]string{"atlas", "--move=ci/cp-1="}, []string{"ci/cp-1=borealis", "ci/cp-1=castor", noFiles}},
		{[]string{"--move", ""}, []string{noSpace}},
	} {
		var out bytes.Buffer
		command := cmd.New("test")
		command.SetOut(&out)
		command.SetErr(io.Discard)
		command.SetArgs(append([]string{"__complete", "--project", root, "host", "remove"}, c.line...))
		if err := command.Execute(); err != nil {
			t.Fatal(err)
		}
		got := strings.Split(strings.TrimSpace(out.String()), "\n")
		if !slices.Equal(got, c.want) {
			t.Errorf("%q offers %q, want %q", c.line, got, c.want)
		}
	}
}
