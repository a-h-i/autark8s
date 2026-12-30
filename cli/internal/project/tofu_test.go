// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func goodTofuRoot() TofuRoot {
	return TofuRoot{
		Cluster: "a", Modules: "oci://registry.example.com/autark8s/tofu-modules",
		State: StateBackend{S3: &S3State{Bucket: "example-tofu-state", Endpoint: "https://s3.region-1.example.com", Region: "region-1"}},
	}
}

// tofuProject is a project with a project file and the clusters a and b.
func tofuProject(t *testing.T) string {
	root := projectWithClusters(t)
	if _, err := Init(root, Platform{Release: "v0.1.0"}); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestAClustersTofuRootWritesTheRootOfACluster(t *testing.T) {
	root := tofuProject(t)
	paths, err := addTofu(root, goodTofuRoot())
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 4 {
		t.Fatalf("wrote %d files, want 4: %v", len(paths), paths)
	}
	read := func(name string) string {
		raw, err := os.ReadFile(filepath.Join(root, "tofu", "clusters", "a", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	for file, lines := range map[string][]string{
		"main.tf": {
			`source       = "oci://registry.example.com/autark8s/tofu-modules//cluster"`,
			`source   = "oci://registry.example.com/autark8s/tofu-modules//cluster-host"`,
		},
		"versions.tf": {
			`bucket                      = "example-tofu-state"`,
			`key                         = "a/terraform.tfstate"`,
			`endpoints                   = { s3 = "https://s3.region-1.example.com" }`,
		},
		"providers.tf": {`cluster      = "a"`},
	} {
		for _, line := range lines {
			if !strings.Contains(read(file), line+"\n") {
				t.Errorf("%s has no line %q", file, line)
			}
		}
	}
}

func TestAModuleInAFolderIsAPathAndInAPackageASubfolder(t *testing.T) {
	for modules, want := range map[string]string{
		"../../../modules":                                   "../../../modules/cluster",
		"../../../modules/":                                  "../../../modules/cluster",
		"oci://registry.example.com/modules":                 "oci://registry.example.com/modules//cluster",
		"oci://registry.example.com/modules//":               "oci://registry.example.com/modules//cluster",
		"oci://registry.example.com/modules?tag=v0.1.0":      "oci://registry.example.com/modules//cluster?tag=v0.1.0",
		"oci://registry.example.com/modules?digest=sha256:a": "oci://registry.example.com/modules//cluster?digest=sha256:a",
	} {
		if got := (TofuRoot{Modules: modules}).Module("cluster"); got != want {
			t.Errorf("%s: got %s, want %s", modules, got, want)
		}
	}
}

func TestAClustersTofuRootRefusesWhatWouldNotWork(t *testing.T) {
	for name, change := range map[string]func(*TofuRoot){
		"no modules":                    func(r *TofuRoot) { r.Modules = "" },
		"modules that break the string": func(r *TofuRoot) { r.Modules = `x"y` },
		"a bucket with a capital":       func(r *TofuRoot) { r.State.S3.Bucket = "Bucket" },
		"an endpoint without https":     func(r *TofuRoot) { r.State.S3.Endpoint = "http://s3.example.com" },
		"an endpoint that is no URL":    func(r *TofuRoot) { r.State.S3.Endpoint = "s3.example.com" },
	} {
		root := tofuProject(t)
		r := goodTofuRoot()
		change(&r)
		if _, err := addTofu(root, r); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if _, err := os.Stat(filepath.Join(root, "tofu")); err == nil {
			t.Errorf("%s: wrote something", name)
		}
	}
}

func TestAClustersTofuRootNamesTheStateInAnErrorAboutItsLocation(t *testing.T) {
	r := goodTofuRoot()
	r.State.S3.Bucket = "Bucket"
	_, err := addTofu(tofuProject(t), r)
	if err == nil || !strings.HasPrefix(err.Error(), `state bucket "Bucket"`) {
		t.Fatalf("got %v", err)
	}
}

func TestAClustersTofuRootWritesNoDNSFileAndNoDNSProvider(t *testing.T) {
	root := tofuProject(t)
	if _, err := addTofu(root, goodTofuRoot()); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "tofu", "clusters", "a")
	if _, err := os.Stat(filepath.Join(dir, "dns.tf")); err == nil {
		t.Error("wrote dns.tf")
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "versions.tf")); strings.Contains(string(raw), "hashicorp/") {
		t.Error("versions.tf pins a DNS provider")
	}
}

func TestAClustersTofuRootWritesAnAbsoluteModulesFolderRelativeToItself(t *testing.T) {
	// macOS's temporary folder is reached through a link.
	real, err := filepath.EvalSymlinks(tofuProject(t))
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ root, modules, want string }{
		"in the project": {real, filepath.Join(real, "platform", "modules") + "/", "../../../platform/modules/cluster"},
		"beside it":      {real, filepath.Join(filepath.Dir(real), "modules"), "../../../../modules/cluster"},
		"in the root":    {real, filepath.Join(real, "tofu", "clusters", "a", "modules"), "./modules/cluster"},
		"through a link": {link, filepath.Join(filepath.Dir(real), "modules"), "../../../../modules/cluster"},
	} {
		r := goodTofuRoot()
		r.Modules = c.modules
		files, err := r.rootFiles(c.root)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var main string
		for _, f := range files {
			if filepath.Base(f.path) == "main.tf" {
				main = string(f.content)
			}
		}
		if want := `"` + c.want + `"`; !strings.Contains(main, want) {
			t.Errorf("%s: main.tf has no source %s:\n%s", name, want, main)
		}
	}
}

// projectWithClusters returns a project that has the clusters a and b.
func projectWithClusters(t *testing.T) string {
	t.Helper()
	root := projectWithHost(t)
	for _, name := range []string{"a", "b"} {
		c := goodCluster()
		c.Name = name
		if _, err := addTopology(root, c); err != nil {
			t.Fatal(err)
		}
	}
	return root
}
