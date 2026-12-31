// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package update_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/gitrepo"
	"github.com/a-h-i/autark8s/cli/internal/update"
)

const (
	rootA          = "tofu/clusters/a/"
	leftBehindData = "testdata/left-behind"
)

func TestAProjectOnGitHubGetsItsHostKeysUnlessItHasSome(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		repo string
		want []string
	}{
		"github.com":          {"  url: " + testRepo + "\n", slices.Sorted(slices.Values(gitrepo.GitHubLines()))},
		"with keys":           {"  url: " + testRepo + "\n  known_hosts:\n    - github.com ssh-ed25519 AAAA\n", []string{"github.com ssh-ed25519 AAAA"}},
		"another host":        {"  url: ssh://git@git.example.com/o/p\n", nil},
		"another port":        {"  url: ssh://git@github.com:2222/o/p\n", nil},
		"over HTTPS, no keys": {"  url: https://github.com/o/p\n", nil},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, "autark8s.yaml", "# Ours.\nrepo:\n"+c.repo)
			if _, err := (update.GitHubHostKeys{}).Apply(update.Env{Root: root}); err != nil {
				t.Fatal(err)
			}
			got := read(t, root, "autark8s.yaml")
			var lines []string
			for l := range strings.Lines(got) {
				if key, ok := strings.CutPrefix(strings.TrimSpace(l), "- "); ok {
					lines = append(lines, key)
				}
			}
			if !slices.Equal(lines, c.want) || !strings.HasPrefix(got, "# Ours.\n") {
				t.Errorf("autark8s.yaml:\n%s", got)
			}
		})
	}
}

func TestTheHostKeysAreAddedAndTheRestOfTheFileStays(t *testing.T) {
	t.Parallel()
	const before, after = "# Ours.\n\nrepo:\n    url: " + testRepo + "   # the deploy key's\n", "\n\ntrust:\n    roots: [ a.pem ]\n\nadmins:\n- ada\n"
	root := t.TempDir()
	write(t, root, "autark8s.yaml", strings.TrimSuffix(before, "\n")+after)
	if _, err := (update.GitHubHostKeys{}).Apply(update.Env{Root: root}); err != nil {
		t.Fatal(err)
	}
	keys := "    known_hosts:"
	for _, line := range slices.Sorted(slices.Values(gitrepo.GitHubLines())) {
		keys += "\n      - " + line
	}
	if got, want := read(t, root, "autark8s.yaml"), before+keys+after; got != want {
		t.Errorf("autark8s.yaml:\n%s\nwant:\n%s", got, want)
	}
}

func TestARepoInFlowStyleGetsTheHostKeysToo(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "autark8s.yaml", "repo: {url: "+testRepo+"}\n")
	if _, err := (update.GitHubHostKeys{}).Apply(update.Env{Root: root}); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Repo struct {
			URL        string   `yaml:"url"`
			KnownHosts []string `yaml:"known_hosts"`
		}
	}
	if err := yaml.Unmarshal([]byte(read(t, root, "autark8s.yaml")), &got); err != nil {
		t.Fatal(err)
	}
	if want := slices.Sorted(slices.Values(gitrepo.GitHubLines())); got.Repo.URL != testRepo || !slices.Equal(got.Repo.KnownHosts, want) {
		t.Errorf("repo is %+v, want the keys %v", got.Repo, want)
	}
}

func TestAProjectWithoutSettingsHasNoHostKeysToGet(t *testing.T) {
	t.Parallel()
	if changed, err := (update.GitHubHostKeys{}).Apply(update.Env{Root: t.TempDir()}); err != nil || len(changed) > 0 {
		t.Errorf("changed %v, %v", changed, err)
	}
}

// rootWithProviders writes a cluster root that has only the providers left behind, and their lock.
func rootWithProviders(t *testing.T, project string) (versions, lock string) {
	t.Helper()
	versions = "terraform {\n  required_providers {\n" + read(t, leftBehindData, "providers.txt") + "  }\n}\n"
	lock = read(t, leftBehindData, "before.lock.hcl")
	write(t, project, rootA+"versions.tf", versions)
	write(t, project, rootA+".terraform.lock.hcl", lock)
	return versions, lock
}

func TestAProjectWhosePathIsAPatternChangesOnlyItself(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	own, other := filepath.Join(dir, "infra[1]"), filepath.Join(dir, "infra1")
	rootWithProviders(t, own)
	versions, _ := rootWithProviders(t, other)
	if _, err := (update.UnusedProviders{}).Apply(update.Env{Root: own}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, other, rootA+"versions.tf"); got != versions {
		t.Errorf("another project's versions.tf:\n%s", got)
	}
	if got := read(t, own, rootA+"versions.tf"); strings.Contains(got, "aws") {
		t.Errorf("its own versions.tf:\n%s", got)
	}
}

func TestClustersThatShareAFileThroughALinkKeepTheirProviders(t *testing.T) {
	t.Parallel()
	const rootB, own = "tofu/clusters/b/", "resource \"aws_s3_bucket\" \"own\" {}\nresource \"azurerm_resource_group\" \"own\" {}\n"
	for name, links := range map[string]map[string]string{
		"versions.tf, the link where it is unused": {rootA + "versions.tf": rootB + "versions.tf"},
		"versions.tf, the link where it is used":   {rootB + "versions.tf": rootA + "versions.tf"},
		"the lock, the link where it is unused":    {rootA + ".terraform.lock.hcl": rootB + ".terraform.lock.hcl"},
		"the lock, the link where it is used":      {rootB + ".terraform.lock.hcl": rootA + ".terraform.lock.hcl"},
		"versions.tf in a folder of its own":       {rootA + "versions.tf": "shared/versions.tf", rootB + "versions.tf": "shared/versions.tf"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			versions, lock := rootWithProviders(t, root)
			write(t, root, rootB+"versions.tf", versions)
			write(t, root, rootB+".terraform.lock.hcl", lock)
			write(t, root, rootB+"own.tf", own)
			write(t, root, "shared/versions.tf", versions)
			for link, target := range links {
				if err := os.Remove(filepath.Join(root, link)); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(root, target), filepath.Join(root, link)); err != nil {
					t.Fatal(err)
				}
			}
			if changed, err := (update.UnusedProviders{}).Apply(update.Env{Root: root}); err != nil || len(changed) > 0 {
				t.Errorf("changed %v, %v", changed, err)
			}
			for _, dir := range []string{rootA, rootB} {
				if read(t, root, dir+"versions.tf") != versions || read(t, root, dir+".terraform.lock.hcl") != lock {
					t.Errorf("%s lost a provider", dir)
				}
			}
		})
	}
}

func TestAnInterruptedRemovalIsFinishedByTheNextRun(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	rootWithProviders(t, root)
	write(t, root, rootA+".terraform.lock.hcl", read(t, leftBehindData, "after.lock.hcl"))
	if _, err := (update.UnusedProviders{}).Apply(update.Env{Root: root}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, root, rootA+"versions.tf"); strings.Contains(got, "aws") || strings.Contains(got, "azurerm") {
		t.Errorf("versions.tf:\n%s", got)
	}
}

func TestVersionsStayWhenTheLockCannotBeRead(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	versions := "terraform {\n  required_providers {\n" + read(t, leftBehindData, "providers.txt") + "  }\n}\n"
	write(t, root, rootA+"versions.tf", versions)
	write(t, root, rootA+".terraform.lock.hcl/a-folder", "")
	if _, err := (update.UnusedProviders{}).Apply(update.Env{Root: root}); err == nil {
		t.Error("no error for a lock that can't be read")
	}
	if got := read(t, root, rootA+"versions.tf"); got != versions {
		t.Errorf("versions.tf:\n%s", got)
	}
}

func TestACRLFLockLosesTheProvidersAndComesOutLF(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	_, lock := rootWithProviders(t, root)
	write(t, root, rootA+".terraform.lock.hcl", toCRLF(lock))
	if _, err := (update.UnusedProviders{}).Apply(update.Env{Root: root}); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, root, rootA+".terraform.lock.hcl"), read(t, leftBehindData, "after.lock.hcl"); got != want {
		t.Errorf("the lock:\n%q\nwant:\n%q", got, want)
	}
}

func TestFilesOpenTofuIgnoresKeepNoProvider(t *testing.T) {
	t.Parallel()
	const own = "resource \"aws_s3_bucket\" \"own\" {}\nresource \"azurerm_resource_group\" \"own\" {}\n"
	root := t.TempDir()
	rootWithProviders(t, root)
	for name, content := range map[string]string{
		".hidden.tf": own, ".broken.tf": "module {\n", ".hidden.tf.json": "{}", ".terraform.tfvars": own, "own.tf~": own, "#own.tf#": own,
		"folder.tf/own.txt": own, "folder.tf.json/own.txt": own,
	} {
		write(t, root, rootA+name, content)
	}
	if err := os.Symlink("ada@host.1234", filepath.Join(root, rootA, ".#main.tf")); err != nil {
		t.Fatal(err)
	}
	changed, err := update.UnusedProviders{}.Apply(update.Env{Root: root})
	if want := []string{rootA + ".terraform.lock.hcl", rootA + "versions.tf"}; err != nil || !slices.Equal(changed, want) {
		t.Errorf("changed %v, %v, want %v", changed, err, want)
	}
}
