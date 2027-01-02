// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
	"github.com/a-h-i/autark8s/cli/internal/topology/topologytest"
)

const (
	syncedFolder  = "kubernetes/ci/controllers/generated/"
	noDisk        = "cp-1: { host: h6, storage_pool: vms, ip_last_octet: 10 }"
	oneDisk       = "cp-1: { host: h6, storage_pool: vms, ip_last_octet: 10, data_disks: { data: { gib: 10, storage_pool: vms } } }"
	volumesOfOne  = `{"items":[{"metadata":{"name":"pvc-1"},"spec":{"nodeName":"cp-1"}}]}`
	filesOnlyHint = "`autark8s cluster sync ci --files-only` writes them without OpenTofu"
	dryRunMessage = "dry run: nothing changed; pass --apply to make the change"
)

// syncProject is a project with the cluster ci, in sync, and stubs of every tool sync runs. The stubs read their answers from
// the folder answers: plan, show, apply and state-rm hold tofu's exit codes, plan.json what tofu show prints, state.json what
// tofu state pull prints, state-rm-out what tofu state rm prints, kubectl its exit code, crd and volumes what kubectl prints.
// The stubs write removed, the addresses tofu state rm removed.
type syncProject struct {
	root, answers, runtimeDir string
}

func newSyncProject(t *testing.T, node string) syncProject {
	t.Helper()
	p := syncProject{t.TempDir(), t.TempDir(), tooltest.RuntimeDir(t)}
	stubTool(t, "sops", "#!/bin/sh\necho sops >>"+p.answers+"/calls\ncase \"$*\" in "+tooltest.TalosCA(t)+" *) printf eA== ;; esac\n")
	stubTool(t, "talosctl", "#!/bin/sh\necho talosctl >>"+p.answers+"/calls\nfor last; do :; done; touch \"$last\"\n")
	stubTool(t, "kubectl", `#!/bin/sh
echo kubectl >>`+p.answers+`/calls
code=$(cat `+p.answers+`/kubectl 2>/dev/null || echo 0)
[ "$code" = 0 ] || { echo "connection refused" >&2; exit "$code"; }
case "$*" in *" crd "*) cat `+p.answers+`/crd 2>/dev/null || true ;; *) cat `+p.answers+`/volumes ;; esac
`)
	stubTool(t, "tofu", `#!/bin/sh
shift
name=$1
[ "$1" != state ] || name=state-$2
echo "tofu $name" >>`+p.answers+`/calls
case "$name" in
init) [ ! -e `+p.answers+`/lock ] || echo new >>"`+p.root+`/tofu/clusters/ci/.terraform.lock.hcl" ;;
plan) for a; do case "$a" in -out=*) echo saved >"${a#-out=}" ;; -json-into=*) cat `+p.answers+`/log.json >"${a#-json-into=}" 2>/dev/null || : ;; esac; done; echo "THE PLAN"; cat `+p.answers+`/warning 2>/dev/null; cat `+p.answers+`/stderr >&2 2>/dev/null ;;
show) for last; do :; done; [ "$(cat "$last")" = saved ] || exit 9; cat `+p.answers+`/plan.json 2>/dev/null || echo '{"format_version":"1.2"}' ;;
apply) for last; do :; done; [ "$(cat "$last")" = saved ] || exit 9; echo "THE APPLY" ;;
state-pull) cat `+p.answers+`/state.json 2>/dev/null ;;
state-rm) shift 2; [ "$1" = -no-color ] || exit 8; shift; echo "$*" >>`+p.answers+`/removed; cat `+p.answers+`/state-rm-out 2>/dev/null ;;
esac
exit "$(cat `+p.answers+`/$name 2>/dev/null || echo 0)"
`)
	p.write(t, "autark8s.yaml", "observability: { ingest: { url: https://ingest.example.com/acme } }\nrepo: { url: \"ssh://git@github.com/o/p\" }\ndns: { infra: { zone: infra.example.com } }\ncertificates: { issuers: { letsencrypt-dns01: { acme: { server: https://acme-v02.api.letsencrypt.org/directory, email: admin@example.com, challenge: dns01 } } } }\n")
	host, err := os.ReadFile(filepath.Join(commandFolder, "..", "..", "internal", "entail", "testdata", "hosts", "h6.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	p.write(t, "topology/hosts/h6.yaml", string(host))
	p.write(t, "kubernetes/ci/controllers/kustomization.yaml", "kind: Kustomization\nresources:\n  - ours\n")
	p.write(t, "talos/ci/secrets.sops.yaml", "{}\n")
	p.write(t, "talos/ci/kubernetes-ca.crt", "x")
	p.write(t, "tofu/clusters/ci/state.sops.yaml", "{}\n")
	p.setNode(t, node)
	if _, err := p.sync(t, noTerminal(), "--files-only"); err != nil {
		t.Fatal(err)
	}
	return p
}

func (p syncProject) write(t *testing.T, rel, text string) {
	t.Helper()
	writeFile(t, filepath.Join(p.root, rel), text)
}

func (p syncProject) read(t *testing.T, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(p.root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (p syncProject) answer(t *testing.T, name, text string) {
	t.Helper()
	writeFile(t, filepath.Join(p.answers, name), text)
}

// stubbed is what a stub wrote to the answers folder, or "".
func (p syncProject) stubbed(t *testing.T, name string) string {
	t.Helper()
	raw, _ := os.ReadFile(filepath.Join(p.answers, name))
	return string(raw)
}

func (p syncProject) setNode(t *testing.T, node string) {
	t.Helper()
	p.write(t, "topology/clusters/ci.yaml", topologytest.Cluster(t, "name: ci\nid: 7\napi_hostname: api.ci.infra.example.com\ntelemetry: { signals: [] }\nnode_pools:\n  controlplane:\n    role: controlplane\n    nodes:\n      "+node+"\n"))
}

// sync runs cluster sync ci with args and fails the test when the run left anything in its private folder.
func (p syncProject) sync(t *testing.T, in io.Reader, args ...string) (string, error) {
	t.Helper()
	return p.syncContext(t.Context(), t, in, args...)
}

func (p syncProject) syncContext(ctx context.Context, t *testing.T, in io.Reader, args ...string) (string, error) {
	t.Helper()
	os.Remove(filepath.Join(p.answers, "calls"))
	out, err := runContext(ctx, in, append([]string{"--project", p.root, "cluster", "sync", "ci"}, args...)...)
	left, _ := filepath.Glob(filepath.Join(p.runtimeDir, "autark8s", "*", "*", "ci", ".private.*"))
	if len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
	return out, err
}

// allCalls are the tools the last sync ran.
func (p syncProject) allCalls(t *testing.T) []string {
	t.Helper()
	raw, _ := os.ReadFile(filepath.Join(p.answers, "calls"))
	return strings.Fields(strings.ReplaceAll(string(raw), "tofu ", "tofu:"))
}

// calls are the tools the last sync ran, without those that decrypt and sign.
func (p syncProject) calls(t *testing.T) []string {
	t.Helper()
	return slices.DeleteFunc(p.allCalls(t), func(c string) bool { return c == "sops" || c == "talosctl" })
}

// files are the project's files under kubernetes/, by path.
func (p syncProject) files(t *testing.T) string {
	t.Helper()
	var all strings.Builder
	err := filepath.WalkDir(filepath.Join(p.root, "kubernetes"), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		all.WriteString(path + "\n" + string(raw))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return all.String()
}

func contains(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("no %q in:\n%s", w, out)
		}
	}
}

func TestSyncOfAnUnchangedClusterShowsAnEmptyPlanAndAsksNothing(t *testing.T) {
	p := newSyncProject(t, noDisk)
	for name, in := range map[string]io.Reader{"no terminal": noTerminal(), "a terminal": interact.AsTerminal(strings.NewReader(""))} {
		out, err := p.sync(t, in)
		if err != nil || strings.Contains(out, "would ") || strings.Contains(out, "\nci: ") || strings.Contains(out, "[y/N]") {
			t.Errorf("%s: %v, %s", name, err, out)
		}
		contains(t, out, "waiting for OpenTofu's plan of ci\n", "ci matches its topology: nothing changed")
		showsNoTool(t, out)
		if got := p.calls(t); !slices.Equal(got, []string{"tofu:init", "tofu:plan"}) {
			t.Errorf("%s: ran %v", name, got)
		}
	}
}

func TestSyncWritesTheCACertificateOfARotatedCAOnTheYesAndCheckLeavesIt(t *testing.T) {
	p := newSyncProject(t, noDisk)
	p.write(t, "talos/ci/kubernetes-ca.crt", "the CA before the rotation")
	for _, args := range [][]string{{"--check"}, {"--files-only"}, {"--verbose"}} {
		out, err := p.sync(t, noTerminal(), args...)
		if ca := p.read(t, "talos/ci/kubernetes-ca.crt"); ca != "the CA before the rotation" {
			t.Errorf("%v wrote the CA: %v, %s", args, err, out)
		}
		if args[0] == "--verbose" {
			contains(t, out, "would change talos/ci/kubernetes-ca.crt", dryRunMessage)
		}
	}
	out, err := p.sync(t, noTerminal(), "--apply")
	if err != nil || p.read(t, "talos/ci/kubernetes-ca.crt") != "x" {
		t.Errorf("%v, %s", err, out)
	}
	contains(t, out, "changed talos/ci/kubernetes-ca.crt")
}

func TestSyncOnlyShowsATopologyEditUntilItIsAgreedTo(t *testing.T) {
	p := newSyncProject(t, noDisk)
	p.setNode(t, oneDisk)
	p.answer(t, "plan", "2")
	before := p.files(t)
	would := []string{"would change " + syncedFolder + "kustomization.yaml", "would create " + syncedFolder + "storage-classes.yaml", "would create " + syncedFolder + "topolvm-nodes-patch.yaml", "THE PLAN"}

	for _, c := range []struct {
		in   io.Reader
		says string
	}{{noTerminal(), dryRunMessage}, {interact.AsTerminal(strings.NewReader("n\n")), "nothing changed"}} {
		out, err := p.sync(t, c.in, "--verbose")
		if err != nil || p.files(t) != before || slices.Contains(p.calls(t), "tofu:apply") {
			t.Errorf("%v, ran %v", err, p.calls(t))
		}
		contains(t, out, append(would, c.says)...)
	}

	for _, c := range []struct {
		in   io.Reader
		args []string
	}{{noTerminal(), []string{"--apply"}}, {interact.AsTerminal(strings.NewReader("y\n")), nil}} {
		p.setNode(t, noDisk)
		if _, err := p.sync(t, noTerminal(), "--apply"); err != nil {
			t.Fatal(err)
		}
		p.setNode(t, oneDisk)
		out, err := p.sync(t, c.in, append(c.args, "--verbose")...)
		if err != nil || !slices.Equal(p.calls(t), []string{"tofu:init", "tofu:plan", "tofu:show", "tofu:apply"}) {
			t.Errorf("%v, ran %v", err, p.calls(t))
		}
		contains(t, out, append(would, "THE APPLY", "created "+syncedFolder+"storage-classes.yaml", "commit and push")...)
		contains(t, p.files(t), "autark8s/controllers/topolvm", "kind: StorageClass")
		if _, err := p.sync(t, noTerminal(), "--check"); err != nil {
			t.Error(err)
		}
	}
}

// interrupting is a terminal where the person answers with Ctrl-C.
type interrupting struct {
	t      *testing.T
	cancel context.CancelFunc
}

func (i interrupting) Read([]byte) (int, error) {
	i.cancel()
	<-i.t.Context().Done()
	return 0, io.EOF
}

func TestCtrlCAtTheQuestionChangesNothing(t *testing.T) {
	p := newSyncProject(t, noDisk)
	p.setNode(t, oneDisk)
	p.answer(t, "plan", "2")
	before := p.files(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if _, err := p.syncContext(ctx, t, interact.AsTerminal(interrupting{t, cancel})); !errors.Is(err, context.Canceled) || p.files(t) != before || slices.Contains(p.calls(t), "tofu:apply") {
		t.Errorf("%v, ran %v", err, p.calls(t))
	}
}

func TestSyncWritesNothingWithoutAPlan(t *testing.T) {
	p := newSyncProject(t, noDisk)
	p.setNode(t, oneDisk)
	before := p.files(t)
	for _, failing := range []string{"init", "plan"} {
		p.answer(t, "init", "0")
		p.answer(t, "plan", "2")
		p.answer(t, failing, "1")
		if _, err := p.sync(t, noTerminal(), "--apply"); err == nil || !strings.Contains(err.Error(), "tofu "+failing) || p.files(t) != before {
			t.Errorf("%s: %v", failing, err)
		}
	}
}

func TestSyncWritesTheFilesWhenTheApplyFails(t *testing.T) {
	p := newSyncProject(t, noDisk)
	p.setNode(t, oneDisk)
	p.answer(t, "plan", "2")
	p.answer(t, "apply", "1")
	out, err := p.sync(t, noTerminal(), "--apply")
	if err == nil || !strings.Contains(err.Error(), "tofu apply") {
		t.Errorf("the failed apply: %v", err)
	}
	contains(t, out, "created "+syncedFolder+"storage-classes.yaml", "Commit the files, and push them once the machines are made: Flux applies what is pushed.\n")
	if _, err := p.sync(t, noTerminal(), "--check"); err != nil {
		t.Error(err)
	}
}

func TestSyncNamesALockFileThatInitChanged(t *testing.T) {
	p := newSyncProject(t, noDisk)
	p.answer(t, "lock", "")
	out, err := p.sync(t, noTerminal())
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "changed tofu/clusters/ci/.terraform.lock.hcl: commit it", "nothing else changed")
}

func TestSyncRemovesTopoLVMWithTheLastDataDisk(t *testing.T) {
	for name, crd := range map[string]string{"no volume": "crd/logicalvolumes.topolvm.io\n", "no TopoLVM in the cluster": ""} {
		p := newSyncProject(t, oneDisk)
		p.setNode(t, noDisk)
		p.answer(t, "plan", "2")
		p.answer(t, "crd", crd)
		p.answer(t, "volumes", `{"items":[]}`)
		before := p.files(t)
		out, err := p.sync(t, noTerminal(), "--verbose")
		if err != nil || p.files(t) != before {
			t.Errorf("%s: %v", name, err)
		}
		contains(t, out, "this removes TopoLVM from ci: its storage classes and its node pods", "remove your own patches", "would remove "+syncedFolder+"storage-classes.yaml", dryRunMessage)
		if strings.Contains(out, "valuable data") {
			t.Errorf("%s: warns of volumes:\n%s", name, out)
		}
		if _, err := p.sync(t, noTerminal(), "--apply"); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if files := p.files(t); strings.Contains(files, "topolvm") || strings.Contains(files, "kind: StorageClass") {
			t.Errorf("%s: TopoLVM is still there:\n%s", name, files)
		}
	}
}

func TestSyncListsTheVolumesOfAClusterThatLosesTopoLVMAndStillRemovesIt(t *testing.T) {
	for _, c := range []struct{ name, kubectl, volumes, says string }{
		{"a volume", "0", volumesOfOne, "pvc-1 on cp-1"},
		{"an API that fails", "1", volumesOfOne, "could not list ci's TopoLVM volumes"},
		{"an answer without a list", "0", "{}", "could not list ci's TopoLVM volumes"},
	} {
		p := newSyncProject(t, oneDisk)
		p.setNode(t, noDisk)
		p.answer(t, "plan", "2")
		p.answer(t, "crd", "crd/logicalvolumes.topolvm.io\n")
		p.answer(t, "kubectl", c.kubectl)
		p.answer(t, "volumes", c.volumes)
		before := p.files(t)
		out, err := p.sync(t, noTerminal())
		if err != nil || p.files(t) != before {
			t.Errorf("%s: %v", c.name, err)
		}
		contains(t, out, "this removes TopoLVM from ci", c.says, "make sure no valuable data is left", afterAFailure, dryRunMessage)
		if strings.Index(out, "this removes TopoLVM from ci") < strings.Index(out, afterAFailure) {
			t.Errorf("%s: the warning is above the list:\n%s", c.name, out)
		}
		if _, err := p.sync(t, noTerminal(), "--apply"); err != nil || strings.Contains(p.files(t), "topolvm") {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestSyncShowsWhatAFailingPlanSaidAndNamesFilesOnly(t *testing.T) {
	p := newSyncProject(t, oneDisk)
	p.setNode(t, noDisk)
	p.answer(t, "plan", "1")
	p.answer(t, "stderr", "Error: no valid credential sources found")
	out, err := p.sync(t, noTerminal())
	if err == nil {
		t.Error("the failed plan passed")
	}
	contains(t, out, "Error: no valid credential sources found", filesOnlyHint)
}

// volumeChange is a change to a libvirt volume, as tofu show -json prints it, in the module at node of host h6.
func volumeChange(node, resource, index, actions string) string {
	module := `module.host[\"h6\"]`
	if node != "" {
		module += `.module.vm[\"` + node + `\"]`
	}
	return `{"address":"` + module + `.libvirt_volume.` + resource + `","type":"libvirt_volume","name":"` + resource + `","index":` + index + `,"change":{"actions":[` + actions + `]}}`
}

func TestSyncNamesEachVolumeThePlanDeletesBeforeItApplies(t *testing.T) {
	const (
		deletes, replaces = `"delete"`, `"delete","create"`
		lost              = "make sure no valuable data is left on these disks before you apply"
		stays             = "the data does not move to the new volume"
		quorum            = "cp-1 is a control plane: its etcd member is lost and is not removed for you; this can break quorum"
		deletesTitle      = "this deletes volumes of ci:\n"
		replacesTitle     = "this replaces volumes of ci:\n"
	)
	for name, c := range map[string]struct {
		changes []string
		lines   []string
		says    string
	}{
		"a removed data disk":       {[]string{volumeChange("w-1", "data", `"fast"`, deletes)}, []string{"DELETE w-1's data disk `fast` on h6"}, deletesTitle + "    w-1's data disk `fast` on h6\n  " + lost + "\n"},
		"a replaced data disk":      {[]string{volumeChange("w-1", "data", `"fast"`, replaces)}, []string{"DELETE w-1's data disk `fast` on h6, and make an empty one"}, replacesTitle + "    w-1's data disk `fast` on h6\n  " + stays + "\n"},
		"created before it deletes": {[]string{volumeChange("w-1", "system", "0", `"create","delete"`)}, []string{"DELETE w-1's system disk on h6, and make an empty one"}, replacesTitle + "    w-1's system disk on h6\n  " + stays + "\n"},
		"a removed control plane":   {[]string{volumeChange("cp-1", "system_controlplane", "0", deletes)}, []string{"DELETE cp-1's system disk on h6"}, deletesTitle + "    cp-1's system disk on h6\n  " + lost + "\n" + quorum + "\n"},
		"a replaced control plane":  {[]string{volumeChange("cp-1", "system_controlplane", "0", replaces)}, []string{"DELETE cp-1's system disk on h6, and make an empty one"}, replacesTitle + "    cp-1's system disk on h6\n  " + stays + "\n" + quorum + "\n"},
		"one of each": {
			[]string{volumeChange("w-1", "data", `"a"`, replaces), volumeChange("w-1", "data", `"b"`, deletes)},
			[]string{"DELETE w-1's data disk `a` on h6, and make an empty one", "DELETE w-1's data disk `b` on h6"},
			deletesTitle + "    w-1's data disk `b` on h6\n  " + lost + "\n" + replacesTitle + "    w-1's data disk `a` on h6\n  " + stays + "\n",
		},
		"images, which hold no data": {
			[]string{volumeChange("w-1", "config_iso", "null", deletes), volumeChange("", "talos_iso", "null", replaces)},
			[]string{"make h6's Talos ISO again", "delete w-1's config ISO on h6"},
			deletesTitle + "    w-1's config ISO on h6\n" + replacesTitle + "    h6's Talos ISO\n",
		},
		"a volume of the project's own": {
			[]string{`{"address":"libvirt_volume.ours","type":"libvirt_volume","name":"ours","change":{"actions":["delete"]}}`},
			[]string{"DELETE libvirt_volume.ours"},
			deletesTitle + "    libvirt_volume.ours\n  " + lost + "\n",
		},
		"no volume deleted": {
			[]string{volumeChange("w-1", "data", `"a"`, `"create"`), volumeChange("w-1", "data", `"b"`, `"update"`), volumeChange("cp-1", "system_controlplane", "0", `"no-op"`), `{"address":"x.y","type":"x","name":"y","change":{"actions":["delete"]}}`},
			[]string{"make w-1's data disk `a` on h6", "change w-1's data disk `b` on h6", "DELETE x.y"},
			"",
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := newSyncProject(t, noDisk)
			p.answer(t, "plan", "2")
			p.answer(t, "plan.json", `{"format_version":"1.2","resource_changes":[`+strings.Join(c.changes, ",")+`]}`)
			// Sync asks the nodes for their version, and none here answers.
			shows := manualDNS + "waiting for OpenTofu's plan of ci\ncould not read the Kubernetes version of any node of ci: this plan is not checked against it.\n" +
				"\nci: 1 change\n\n 1. Machines\n      " + strings.Join(c.lines, "\n      ") + "\n\n"
			out, err := p.sync(t, noTerminal())
			if err != nil || out != shows+c.says+dryRunMessage+"\n" {
				t.Errorf("the dry run: %v:\n%s", err, out)
			}
			out, err = p.sync(t, noTerminal(), "--apply")
			if err != nil || !strings.HasPrefix(out, shows+c.says) || !slices.Contains(p.calls(t), "tofu:apply") {
				t.Errorf("the apply: %v, ran %v:\n%s", err, p.calls(t), out)
			}
		})
	}
}

// manualDNS is what sync says of a cluster whose project states a zone and no provider.
const manualDNS = "dns: no dns.infra.provider: make api.ci.infra.example.com A 203.0.113.6 yourself\n"

// dnsChange is a change to a DNS resource, as tofu show -json prints it.
func dnsChange(address, typ, change string) string {
	return `{"address":"` + address + `","type":"` + typ + `","name":"dns","change":` + change + `}`
}

func TestSyncRefusesAPlanThatDeletesDNSBeforeItConfirms(t *testing.T) {
	for name, c := range map[string]struct {
		changes []string
		refuse  string
	}{
		"a DNS zone": {
			[]string{dnsChange("azurerm_dns_zone.cluster", "azurerm_dns_zone", `{"actions":["delete"]}`)},
			"azurerm_dns_zone.cluster",
		},
		"a role assignment on a zone": {
			[]string{dnsChange("azurerm_role_assignment.dns", "azurerm_role_assignment", `{"actions":["delete"],"before":{"scope":"/subscriptions/s/resourceGroups/rg/providers/Microsoft.Network/dnszones/ci.example.com"}}`)},
			"azurerm_role_assignment.dns",
		},
		"a role assignment on a resource group": {
			[]string{dnsChange("azurerm_role_assignment.dns", "azurerm_role_assignment", `{"actions":["delete"],"before":{"scope":"/subscriptions/s/resourceGroups/rg"}}`)},
			"",
		},
	} {
		for _, args := range [][]string{nil, {"--apply"}} {
			t.Run(strings.Join(append([]string{name}, args...), " "), func(t *testing.T) {
				p := newSyncProject(t, noDisk)
				p.answer(t, "plan", "2")
				p.answer(t, "plan.json", `{"format_version":"1.2","resource_changes":[`+strings.Join(c.changes, ",")+`]}`)
				out, err := p.sync(t, noTerminal(), args...)
				if c.refuse == "" {
					if err != nil {
						t.Fatalf("refused: %v", err)
					}
				} else if err == nil || !strings.Contains(err.Error(), c.refuse) || !strings.Contains(err.Error(), "autark8s cluster tofu ci -- apply") {
					t.Fatalf("got %v:\n%s", err, out)
				}
				if applied, want := slices.Contains(p.calls(t), "tofu:apply"), c.refuse == "" && args != nil; applied != want {
					t.Errorf("applied: %t, want %t: %v", applied, want, p.calls(t))
				}
			})
		}
	}
}

func TestSyncAppliesNothingWhenItCantReadThePlan(t *testing.T) {
	for name, c := range map[string]struct{ show, json, says string }{
		"tofu show fails":        {"1", "", "reading the plan: tofu"},
		"an answer without plan": {"0", `{"password":"sentinel"}`, "did not print a plan"},
		"an answer cut short":    {"0", `{"format_version":"1.2","password":"sentinel`, "did not print a plan"},
	} {
		p := newSyncProject(t, noDisk)
		p.setNode(t, oneDisk)
		p.answer(t, "plan", "2")
		p.answer(t, "show", c.show)
		p.answer(t, "plan.json", c.json)
		before := p.files(t)
		out, err := p.sync(t, noTerminal(), "--apply")
		if err == nil || !strings.Contains(err.Error(), c.says) || p.files(t) != before || slices.Contains(p.calls(t), "tofu:apply") {
			t.Errorf("%s: %v, ran %v", name, err, p.calls(t))
			continue
		}
		if strings.Contains(out+err.Error(), "sentinel") {
			t.Errorf("%s: shows the plan's JSON", name)
		}
	}
}

func TestSyncWithoutAnAgeKeyNamesFilesOnlyWhenAFileWouldChange(t *testing.T) {
	p := newSyncProject(t, noDisk)
	stubTool(t, "sops", "#!/bin/sh\necho no key could decrypt the data >&2\nexit 1\n")
	if out, err := p.sync(t, noTerminal()); err == nil || strings.Contains(out, filesOnlyHint) {
		t.Errorf("no file would change: %v, %s", err, out)
	}
	p.setNode(t, oneDisk)
	out, err := p.sync(t, noTerminal())
	if err == nil {
		t.Error("the run without a key passed")
	}
	contains(t, out, filesOnlyHint)
}

func TestSyncCheckNamesEachStaleFileAndRunsNoTool(t *testing.T) {
	p := newSyncProject(t, noDisk)
	if out, err := p.sync(t, noTerminal(), "--check"); err != nil || out != "" || len(p.allCalls(t)) != 0 {
		t.Errorf("in sync: %v, %s, ran %v", err, out, p.allCalls(t))
	}
	p.setNode(t, oneDisk)
	p.write(t, "kubernetes/ci/controllers/kustomization.yaml", "kind: Kustomization\nresources:\n  - ours\n")
	before := p.files(t)
	_, err := p.sync(t, noTerminal(), "--check")
	if err == nil {
		t.Fatal("stale files passed")
	}
	contains(t, err.Error(), "autark8s cluster sync ci", "create "+syncedFolder+"storage-classes.yaml", "change "+syncedFolder+"kustomization.yaml", "change kubernetes/ci/controllers/kustomization.yaml")
	if p.files(t) != before || len(p.allCalls(t)) != 0 {
		t.Errorf("ran %v", p.allCalls(t))
	}
}

func TestSyncSaysWhatLeavesWithTheLastRootBeforeItApplies(t *testing.T) {
	p := newSyncProject(t, noDisk)
	root, err := os.ReadFile(filepath.Join("..", "..", "..", "fixture-projects", "forgejo", "trust", "fixture-root.pem"))
	if err != nil {
		t.Fatal(err)
	}
	p.write(t, "trust/root.pem", string(root))
	settings := p.read(t, "autark8s.yaml")
	p.write(t, "autark8s.yaml", settings+"trust: { roots: [trust/root.pem] }\n")
	out, err := p.sync(t, noTerminal(), "--files-only")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "this adds trust-manager to ci")
	p.write(t, "autark8s.yaml", settings)
	p.answer(t, "plan", "2")
	out, _ = p.sync(t, noTerminal())
	bundleWarning := "the ConfigMap and the Secret autark8s-trust-roots leave every namespace"
	contains(t, out, "this removes trust-manager and its bundle from ci, and the platform's patches that read it from the controllers and apps layers",
		bundleWarning, "won't start again", "endpointCA", afterAFailure, dryRunMessage)
	if strings.Index(out, bundleWarning) < strings.Index(out, afterAFailure) {
		t.Errorf("the warning is above the list:\n%s", out)
	}
	if !strings.Contains(p.read(t, "kubernetes/ci/controllers/generated/kustomization.yaml"), "trust-roots") {
		t.Error("a dry run removed the part")
	}
}

func TestSyncFilesOnlyWritesTheFilesAndRunsNoTool(t *testing.T) {
	p := newSyncProject(t, noDisk)
	p.setNode(t, oneDisk)
	out, err := p.sync(t, noTerminal(), "--files-only")
	if err != nil || len(p.allCalls(t)) != 0 {
		t.Errorf("%v, ran %v", err, p.allCalls(t))
	}
	contains(t, out, "created "+syncedFolder+"storage-classes.yaml")
	p.setNode(t, noDisk)
	out, err = p.sync(t, noTerminal(), "--files-only")
	if err != nil || len(p.allCalls(t)) != 0 || strings.Contains(p.files(t), "topolvm") {
		t.Errorf("the last disk gone: %v, ran %v", err, p.allCalls(t))
	}
	contains(t, out, "this removes TopoLVM from ci", "make sure no valuable data is left", "removed "+syncedFolder+"storage-classes.yaml")
}

func TestAClusterCommandWithoutATerminalNamesTheMissingCluster(t *testing.T) {
	for _, verb := range []string{"sync", "kubeconfig", "talosconfig"} {
		if _, err := runIn(t, noTerminal(), "cluster", verb); err == nil || err.Error() != "missing <cluster>" {
			t.Errorf("%s: %v", verb, err)
		}
	}
}

func TestSyncThatCannotReadTheCAFailsBeforeAnyPlanAndNamesTheBundle(t *testing.T) {
	p := newSyncProject(t, noDisk)
	stubTool(t, "sops", "#!/bin/sh\necho no key could decrypt the data >&2\nexit 1\n")
	out, err := p.sync(t, noTerminal())
	if err == nil || !strings.Contains(out+err.Error(), "talos/ci/secrets.sops.yaml") || len(p.calls(t)) != 0 {
		t.Errorf("no key: %v, %s, ran %v", err, out, p.calls(t))
	}
	p.setNode(t, oneDisk)
	out, err = p.sync(t, noTerminal())
	if err == nil {
		t.Error("the run without a key passed")
	}
	contains(t, out, "would create "+syncedFolder+"storage-classes.yaml", filesOnlyHint)
	p.setNode(t, noDisk)
	os.Remove(filepath.Join(p.root, "talos", "ci", "secrets.sops.yaml"))
	out, err = p.sync(t, noTerminal())
	if err == nil || !strings.Contains(out+err.Error(), "talos/ci/secrets.sops.yaml") || len(p.allCalls(t)) != 0 {
		t.Errorf("no bundle: %v, %s, ran %v", err, out, p.allCalls(t))
	}
}

func TestSyncRefusesAFaultInWhatTheClusterRefersToBeforeItDoesAnything(t *testing.T) {
	for name, c := range map[string]struct{ file, was, is, says string }{
		"a VM on an unlisted host": {"topology/clusters/ci.yaml", "hosts: [h6]", "hosts: [h5]", "topology/clusters/ci.yaml: a VM is on a host that hosts does not list: cp-1 on h6"},
		"no Kubernetes version":    {"topology/clusters/ci.yaml", "kubernetes_version:", "# kubernetes_version:", "topology/clusters/ci.yaml:\n  - at '': missing property 'kubernetes_version'"},
		"a field nothing reads":    {"topology/hosts/h6.yaml", "reserve_mib: 0", "reserve_mib: none", "topology/hosts/h6.yaml:\n  - at '/reserve_mib'"},
		"an unknown setting":       {"autark8s.yaml", "repo:", "repos: {}\nrepo:", "autark8s.yaml:\n  - at '': additional properties 'repos' not allowed"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newSyncProject(t, noDisk)
			text := p.read(t, c.file)
			if !strings.Contains(text, c.was) {
				t.Fatalf("%s does not hold %q:\n%s", c.file, c.was, text)
			}
			p.write(t, c.file, strings.Replace(text, c.was, c.is, 1))
			before := projectTree(t, p.root)
			for _, args := range [][]string{{"--check"}, {"--files-only"}, {"--apply"}} {
				_, err := p.sync(t, noTerminal(), args...)
				if err == nil || !strings.Contains(err.Error(), c.says) || len(p.allCalls(t)) > 0 {
					t.Errorf("%v: %v, ran %v; want %q and no tool", args, err, p.allCalls(t), c.says)
				}
			}
			if !maps.Equal(before, projectTree(t, p.root)) {
				t.Error("a refused sync changed the project")
			}
		})
	}
}

func TestSyncWarnsOnceOfAFaultItDoesNotUse(t *testing.T) {
	p := newSyncProject(t, noDisk)
	p.write(t, "topology/vswitches/storage.yaml", "name: storage\nvlan: none\nclusters: {}\n")
	out, err := p.sync(t, noTerminal(), "--files-only")
	if err != nil || strings.Count(out, "warning: ") != 1 || !strings.Contains(out, "topology/vswitches/storage.yaml") {
		t.Errorf("%v:\n%s", err, out)
	}
}
