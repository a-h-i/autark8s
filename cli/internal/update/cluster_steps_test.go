// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update/updatetest"
)

const (
	controllersA  = "kubernetes/a/controllers/"
	storageOrigin = "the cluster's data disks. Don't edit.\nkind: StorageClass\n"
)

func TestTopoLVMMovesToTheGeneratedFolderOnlyAsItWasWritten(t *testing.T) {
	t.Parallel()
	const (
		all    = "resources:\n  - ../../autark8s/controllers/cilium\n  - ../../autark8s/controllers/topolvm\n  - topolvm/storage-classes.yaml\npatches:\n  - path: topolvm/topolvm-nodes-patch.yaml\n"
		moved  = "resources:\n  - ../../autark8s/controllers/cilium\n  # What the topology entails, written by `autark8s cluster sync`.\n  - generated\n"
		header = clusterSyncHeader + "topology/clusters/a.yaml. Don't edit.\n"
	)
	written := renderStorageHeader + storageOrigin
	for name, c := range map[string]struct {
		own     string
		storage string // both files of topolvm/; empty for none
		after   string
		body    string // the generated kustomization, without its header; empty for none
		left    bool
	}{
		"as autark8s wrote it":     {all, written, moved, generatedWithTopoLVM, false},
		"with a patch of its own":  {all + "  - path: ours.yaml\n", written, moved + "patches:\n  - path: ours.yaml\n", generatedWithTopoLVM, false},
		"no TopoLVM":               {"resources:\n  - ours\n", "", "resources:\n  - ours\n  # What the topology entails, written by `autark8s cluster sync`.\n  - generated\n", generatedEmpty, false},
		"no resources":             {"kind: Kustomization\n", "", "kind: Kustomization\nresources:\n  # What the topology entails, written by `autark8s cluster sync`.\n  - generated\n", generatedEmpty, false},
		"files written by hand":    {all, "kind: StorageClass\n", all, "", true},
		"no files":                 {all, "", all, "", true},
		"one of the three entries": {"resources:\n  - ../../autark8s/controllers/topolvm\n", written, "resources:\n  - ../../autark8s/controllers/topolvm\n", "", true},
		"moved already":            {"resources:\n  - generated\n", written, "resources:\n  - generated\n", "", false},
	} {
		files := map[string]string{entryFile: "", controllersA + "kustomization.yaml": c.own}
		if c.storage != "" {
			for _, file := range storageFiles {
				files[controllersA+"topolvm/"+file] = c.storage
			}
		}
		root := projectAt(t, files)
		var out strings.Builder
		changed, err := GeneratedFolder{}.Apply(Env{Root: root, Out: &out})
		if got := updatetest.Read(t, root, controllersA+"kustomization.yaml"); err != nil || got != c.after || (len(changed) > 0) != (c.body != "") {
			t.Errorf("%s: changed %v, %v:\n%swant\n%s", name, changed, err, got, c.after)
		}
		if strings.HasPrefix(out.String(), "left "+controllersA+"kustomization.yaml as it is: ") != c.left {
			t.Errorf("%s: printed %q", name, out.String())
		}
		if c.body != "" {
			if got := updatetest.Read(t, root, controllersA+"generated/kustomization.yaml"); got != header+c.body {
				t.Errorf("%s: the generated list is\n%s", name, got)
			}
		}
		_, gone := os.Stat(filepath.Join(root, controllersA, "topolvm"))
		if c.body == generatedWithTopoLVM {
			if !os.IsNotExist(gone) {
				t.Errorf("%s: the old folder is left", name)
			}
			for _, file := range storageFiles {
				if got := updatetest.Read(t, root, controllersA+"generated/"+file); got != clusterSyncHeader+storageOrigin {
					t.Errorf("%s: %s is\n%s", name, file, got)
				}
			}
		} else if c.storage != "" && gone != nil {
			t.Errorf("%s: the project's files are gone", name)
		}
	}
}

func TestTheAdoptersFilesBesideTopoLVMsStay(t *testing.T) {
	t.Parallel()
	files := map[string]string{entryFile: "", controllersA + "topolvm/ours.yaml": "a: 1\n",
		controllersA + "kustomization.yaml": "resources:\n  - ../../autark8s/controllers/topolvm\n  - topolvm/storage-classes.yaml\npatches:\n  - path: topolvm/topolvm-nodes-patch.yaml\n  - path: topolvm/ours.yaml\n"}
	for _, file := range storageFiles {
		files[controllersA+"topolvm/"+file] = renderStorageHeader + storageOrigin
	}
	root := projectAt(t, files)
	if _, err := (GeneratedFolder{}).Apply(Env{Root: root, Out: &strings.Builder{}}); err != nil {
		t.Fatal(err)
	}
	if updatetest.Read(t, root, controllersA+"topolvm/ours.yaml") != "a: 1\n" || !strings.Contains(updatetest.Read(t, root, controllersA+"kustomization.yaml"), "topolvm/ours.yaml") {
		t.Error("the patch of the project's own is lost")
	}
}

func TestAClustersFilesAreThoseOfEachClusterWithAnEntry(t *testing.T) {
	t.Parallel()
	root := projectAt(t, map[string]string{entryFile: "", "kubernetes/b/b.autark8s.yaml": "", "kubernetes/c/other.autark8s.yaml": "", "kubernetes/settings/a.yaml": ""})
	for path, want := range map[string]string{"kubernetes/<cluster>/x.yaml": "kubernetes/a/x.yaml kubernetes/b/x.yaml", "dashboards/x.json": "dashboards/x.json"} {
		if got, err := clusterPaths(root, path); err != nil || strings.Join(got, " ") != want {
			t.Errorf("%s: got %v, %v, want %s", path, got, err, want)
		}
	}
}

func TestOnlyAnArtifactOnGhcrWithoutACheckGetsOne(t *testing.T) {
	t.Parallel()
	const spec = "kind: OCIRepository\nspec:\n  url: "
	root := projectAt(t, map[string]string{
		entryFile:                      spec + "oci://ghcr.io/a-h-i/autark8s/kubernetes\n  interval: 1h\n",
		"kubernetes/b/b.autark8s.yaml": spec + "oci://registry.example.com/kubernetes\n",
		"kubernetes/c/c.autark8s.yaml": spec + "oci://ghcr.io/a-h-i/autark8s/kubernetes\n  verify: { provider: notation }\n",
	})
	changed, err := SignatureCheck{}.Apply(Env{Root: root})
	if err != nil || strings.Join(changed, " ") != entryFile {
		t.Errorf("changed %v, %v", changed, err)
	}
	if got := updatetest.Read(t, root, entryFile); !strings.HasPrefix(got, spec+"oci://ghcr.io/a-h-i/autark8s/kubernetes\n  interval: 1h\n  # Flux takes the release only with") || !strings.Contains(got, `^https://github\.com/a-h-i/autark8s/\.github/workflows/release\.yaml@refs/tags/v`) {
		t.Errorf("the entry is\n%s", got)
	}
}

func TestAClusterOnTheOldDNSIsKeptFromCrossing(t *testing.T) {
	t.Parallel()
	const provider = "dns: { infra: { provider: main } }\n"
	const legacy = "resources:\n  - ../../autark8s/controllers/external-dns\n"
	for name, c := range map[string]struct {
		files    map[string]string
		affected string
	}{
		"no cluster":                          {map[string]string{projectFile: provider, "kubernetes/settings/a.yaml": "", "kubernetes/autark8s/controllers/kustomization.yaml": legacy}, ""},
		"moved off":                           {map[string]string{projectFile: provider, "topology/clusters/a.yaml": "", controllersA + "kustomization.yaml": "resources:\n  - generated\n"}, ""},
		"a dns.tf beside a provider":          {map[string]string{projectFile: provider, "tofu/clusters/b/dns.tf": "", "tofu/clusters/a/dns.tf": "", "topology/clusters/c.yaml": ""}, "a, b"},
		"a dns.tf of the project's own":       {map[string]string{projectFile: "admins: {}\n", "tofu/clusters/a/dns.tf": ""}, ""},
		"a dns.tf and the old settings":       {map[string]string{projectFile: "admins: {}\n", "tofu/clusters/a/dns.tf": "", "kubernetes/settings/dns-vars.yaml": "data: { DNS_DOMAIN: example.com }\n"}, "a"},
		"the old settings alone":              {map[string]string{projectFile: "admins: {}\n", "topology/clusters/a.yaml": "", "kubernetes/settings/dns-vars.yaml": "data: { DNS_DOMAIN: example.com }\n"}, ""},
		"an old entry, without autark8s.yaml": {map[string]string{controllersA + "kustomization.yaml": legacy}, "a"},
	} {
		got, err := checkLegacyDNS(projectAt(t, c.files))
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if first, _, _ := strings.Cut(got, "\n"); c.affected == "" && got != "" || c.affected != "" && !strings.HasSuffix(first, "an unmigrated dns.tf: "+c.affected) {
			t.Errorf("%s: got %q, want the clusters %q", name, got, c.affected)
		}
	}
}

func TestWhatCannotBeReadIsNotTakenForNoOldDNS(t *testing.T) {
	t.Parallel()
	const broken = "data: [\n"
	for file, files := range map[string]map[string]string{
		projectFile:                         {"topology/clusters/a.yaml": ""},
		"kubernetes/settings/dns-vars.yaml": {projectFile: "admins: {}\n", "topology/clusters/a.yaml": ""},
		controllersA + "kustomization.yaml": {projectFile: "admins: {}\n"},
	} {
		files[file] = broken
		root := projectAt(t, files)
		got, err := checkLegacyDNS(root)
		if err == nil || !strings.HasPrefix(strings.TrimPrefix(err.Error(), root+"/"), file+": yaml: ") {
			t.Errorf("with %s broken: got %q, %v", file, got, err)
		}
	}
}
