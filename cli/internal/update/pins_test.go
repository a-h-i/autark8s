// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/update/updatetest"
)

const (
	pinnedMise   = "[tools.autark8s]\nversion = \"v0.1.0\" # ours\n"
	entryFile    = "kubernetes/a/a.autark8s.yaml"
	entryHead    = "apiVersion: source.toolkit.fluxcd.io/v1\nkind: OCIRepository\nmetadata: { name: autark8s }\nspec:\n  url: "
	mainFile     = "tofu/clusters/a/main.tf"
	mirrorSource = "oci://registry.example.com/tofu//cluster-host?tag=v0.1.0"
)

func requirementsOf(entry string) string {
	return "collections:\n  - name: community.general\n    version: 1.0.0\n  - name: " + entry + " # the platform's\n"
}

func moduleOf(name, source string) string {
	return "module \"" + name + "\" {\n  source = \"" + source + "\" # pinned\n}\n"
}

func projectAt(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for file, content := range files {
		updatetest.Write(t, root, file, content)
	}
	return root
}

func TestEveryPinMovesAndNothingBesideIt(t *testing.T) {
	t.Parallel()
	entry := entryHead + "\"oci://registry.example.com/kubernetes\"\n  insecure: true\n  ref:\n    tag: 'v0.1.0' # the release\n    digest: sha256:p1\n---\nkind: Kustomization\nspec: { ref: { tag: v0.1.0 } }\n"
	main := moduleOf("cluster", release.ModuleArtifact+"//cluster?digest=sha256:m1") + moduleOf("host", mirrorSource) + moduleOf("mine", "./v0.1.0") + "module \"computed\" {\n  source = var.v0\n}\n"
	root := projectAt(t, map[string]string{miseFile: pinnedMise, ansibleFile: requirementsOf(release.CollectionURL("v0.1.0")), entryFile: entry, mainFile: main,
		"kubernetes/a/other.yaml": entry})
	pins, err := readPins(root)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := pins.release(); err != nil || got != "v0.1.0" {
		t.Errorf("the project pins %s, %v", got, err)
	}
	if mirrors := pins.mirrors(); len(mirrors) != 3 || !mirrors[1].insecure || mirrors[0].insecure {
		t.Errorf("the mirrors are %v", mirrors)
	}
	changed, err := pins.apply("v0.2.0", verified{map[string]string{"v0.2.0": "sha256:p2"}, map[string]string{"v0.2.0": "sha256:m2"}})
	if want := strings.Join([]string{ansibleFile, entryFile, miseFile, mainFile}, " "); err != nil || strings.Join(changed, " ") != want {
		t.Errorf("changed %v, %v, want %s", changed, err, want)
	}
	moved := strings.NewReplacer("'v0.1.0'", "'v0.2.0'", "sha256:p1", "sha256:p2", "sha256:m1", "sha256:m2", "tag=v0.1.0", "tag=v0.2.0")
	for file, want := range map[string]string{miseFile: "[tools.autark8s]\nversion = \"v0.2.0\" # ours\n", ansibleFile: requirementsOf(release.CollectionURL("v0.2.0")),
		entryFile: moved.Replace(entry), mainFile: moved.Replace(main), "kubernetes/a/other.yaml": entry} {
		if got := updatetest.Read(t, root, file); got != want {
			t.Errorf("%s is\n%swant\n%s", file, got, want)
		}
	}
}

func TestAPinThatCannotBeReadIsNamed(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ file, text, want string }{
		"no version of autark8s":     {miseFile, "[tools]\nnode = \"22\"\n", "mise.toml pins no version of autark8s"},
		"no entry of the platform":   {ansibleFile, "collections:\n  - name: community.general\n", ansibleFile + " has no entry for the platform's host collection"},
		"requirements not YAML":      {ansibleFile, "collections: [", ansibleFile + ": "},
		"an entry file without it":   {entryFile, "kind: Kustomization\n", entryFile + " has no OCIRepository"},
		"an artifact without a tag":  {entryFile, entryHead + release.PlatformArtifact + "\n  ref: { semver: 1.x }\n", entryFile + ": the OCIRepository has no spec.url or spec.ref.tag"},
		"a tag of several lines":     {entryFile, entryHead + release.PlatformArtifact + "\n  ref:\n    tag: |\n      v0.1.0\n", entryFile + ": line 7: expected a one-line scalar"},
		"a module without a version": {mainFile, moduleOf("cluster", release.ModuleArtifact+"//cluster"), mainFile + ": module.cluster source \"" + release.ModuleArtifact + "//cluster\" has no ?tag= or ?digest="},
		"a main.tf not HCL":          {mainFile, "module {", mainFile + ": "},
	} {
		root := projectAt(t, map[string]string{miseFile: pinnedMise, c.file: c.text})
		if _, err := readPins(root); err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %s", name, err, c.want)
		}
	}
}

func TestAPinOnAFolderIsNamedWithoutTheCredentialsOfAnAddress(t *testing.T) {
	t.Parallel()
	root := projectAt(t, map[string]string{
		miseFile:    "[tools]\n",
		ansibleFile: requirementsOf("https://mona:s3cret@mirror.example.com/autark8s-host-0.1.0.tar.gz"),
		mainFile:    moduleOf("cluster", "../../../../autark8s/tofu/modules/cluster"),
	})
	pins, err := readPins(root)
	if err != nil {
		t.Fatal(err)
	}
	says(t, "the folders", root, pins.refuseFolders(), "the project pins a folder of the platform, not a release; it follows that checkout and cannot be updated:\n"+
		"  "+ansibleFile+": the platform's collection on line 4\n  "+mainFile+": module.cluster source ../../../../autark8s/tofu/modules/cluster")
	if _, err := pins.apply("v0.2.0", nil); err == nil {
		t.Error("the pins moved")
	}
}

func TestAModuleOnGhcrGoesFromItsTagToTheVerifiedDigest(t *testing.T) {
	t.Parallel()
	byDigest := moduleOf("other", release.ModuleArtifact+"//cluster-host?digest=sha256:m2")
	root := projectAt(t, map[string]string{miseFile: pinnedMise,
		mainFile: moduleOf("cluster", release.ModuleArtifact+"//cluster?tag=v0.2.0") + moduleOf("host", mirrorSource) + byDigest})
	env := Env{Root: root, Version: "v0.2.0", Digests: verified{Modules: map[string]string{"v0.2.0": "sha256:m2"}}}
	changed, err := ModuleDigest{}.Apply(env)
	if err != nil || len(changed) != 1 || changed[0] != mainFile {
		t.Errorf("changed %v, %v", changed, err)
	}
	if got, want := updatetest.Read(t, root, mainFile), moduleOf("cluster", release.ModuleArtifact+"//cluster?digest=sha256:m2")+moduleOf("host", mirrorSource)+byDigest; got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	if got := updatetest.Read(t, root, miseFile); got != pinnedMise {
		t.Errorf("mise.toml is\n%s", got)
	}
	env.Version = "v0.3.0"
	updatetest.Write(t, root, mainFile, moduleOf("cluster", release.ModuleArtifact+"//cluster?tag=v0.3.0"))
	_, err = ModuleDigest{}.Apply(env)
	says(t, "a digest that was not verified", root, err, mainFile+": module.cluster source: "+release.ModuleArtifact+":v0.3.0 was not verified")
}
