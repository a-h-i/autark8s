// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// projectTree lists every file and folder under root, with each file's content.
func projectTree(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			files[path] = "folder"
			return nil
		}
		raw, err := os.ReadFile(path)
		files[path] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestClusterAddThatCannotRenderWritesNothingAndCanBeRunAgain(t *testing.T) {
	root := clusterProject(t)
	two := filepath.Join(root, "topology", "vswitches")
	for _, name := range []string{"one", "two"} {
		writeFile(t, filepath.Join(two, name+".yaml"), "name: "+name+"\nclusters:\n  ci: {}\n")
	}
	args := append([]string{"--project", root}, clusterArgs("ci", "--modules", "../m", "--tag", "v0.0.1")...)
	before := projectTree(t, root)
	out, err := run(t, args...)
	if err == nil || !strings.Contains(err.Error(), "more than one vSwitch file") {
		t.Fatalf("got %v, want the vSwitch files named", err)
	}
	if strings.Contains(out, "created ") || strings.Contains(out, "next:") {
		t.Errorf("a failed run reports success:\n%s", out)
	}
	if !maps.Equal(before, projectTree(t, root)) {
		t.Error("a failed run changed the project")
	}
	if err := os.Remove(filepath.Join(two, "two.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, args...); err != nil {
		t.Errorf("after the fix: %v", err)
	}
}

func TestClusterAddWithModulesThatDoNotVerifyWritesNothing(t *testing.T) {
	root := clusterProject(t)
	before := projectTree(t, root)
	_, err := runVerified(t, fakeVerifier{refuse: map[string]string{"v0.0.1": "bad signature"}},
		append([]string{"--project", root}, clusterArgs("ci", "--modules", "oci://ghcr.io/a-h-i/autark8s/tofu?tag=v0.0.1", "--tag", "v0.0.1")...)...)
	if err == nil || !strings.Contains(err.Error(), "bad signature") {
		t.Fatalf("got %v", err)
	}
	if !maps.Equal(before, projectTree(t, root)) {
		t.Error("a refused run changed the project")
	}
}

func TestClusterAddPinsThePlatformReleaseByItsVerifiedDigest(t *testing.T) {
	entry := func(root string) string {
		raw, err := os.ReadFile(filepath.Join(root, "kubernetes", "ci", "ci.autark8s.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	given := "sha256:" + strings.Repeat("ab", 32)
	for name, c := range map[string]struct {
		flags []string
		want  string
	}{
		"the release's artifact": {nil, "    digest: " + fakeDigest("v0.0.1") + "\n"},
		"a digest given":         {[]string{"--digest", given}, "    digest: " + given + "\n"},
	} {
		t.Run(name, func(t *testing.T) {
			root := clusterProject(t)
			args := append([]string{"--project", root}, clusterArgs("ci", "--modules", "../m", "--tag", "v0.0.1")...)
			if _, err := run(t, append(args, c.flags...)...); err != nil {
				t.Fatal(err)
			}
			if got := entry(root); !strings.Contains(got, c.want) {
				t.Errorf("the entry file lacks %q:\n%s", c.want, got)
			}
		})
	}
}

func TestClusterAddFromAnotherArtifactWithoutItsDigestWritesNothing(t *testing.T) {
	for name, artifact := range map[string]string{
		"a mirror": "oci://registry.example.com/mirror/kubernetes",
		"a fork":   "oci://ghcr.io/example-org/autark8s/kubernetes",
	} {
		t.Run(name, func(t *testing.T) {
			root := clusterProject(t)
			before := projectTree(t, root)
			_, err := run(t, append([]string{"--project", root}, clusterArgs("ci", "--modules", "../m", "--tag", "v0.0.1", "--artifact", artifact)...)...)
			if err == nil || !strings.Contains(err.Error(), "--digest") {
				t.Fatalf("got %v, want --digest named", err)
			}
			if !maps.Equal(before, projectTree(t, root)) {
				t.Error("a refused run changed the project")
			}
		})
	}
}

func TestClusterAddWithAPlatformReleaseThatDoesNotVerifyWritesNothing(t *testing.T) {
	root := clusterProject(t)
	before := projectTree(t, root)
	_, err := runVerified(t, fakeVerifier{refuse: map[string]string{"v0.0.1": "bad signature"}},
		append([]string{"--project", root}, clusterArgs("ci", "--modules", "../m", "--tag", "v0.0.1")...)...)
	if err == nil || !strings.Contains(err.Error(), "bad signature") {
		t.Fatalf("got %v", err)
	}
	if !maps.Equal(before, projectTree(t, root)) {
		t.Error("a refused run changed the project")
	}
}

func TestClusterAddSaysTheRepositoryIsMissingBeforeItAsksForAnything(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	_, err := run(t, "--project", root, "cluster", "add")
	if err == nil || !strings.Contains(err.Error(), "autark8s repo set") {
		t.Errorf("got %v, want the repo.url message", err)
	}
}
