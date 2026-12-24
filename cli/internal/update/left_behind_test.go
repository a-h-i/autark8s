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

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/gitrepo"
	"github.com/a-h-i/autark8s/cli/internal/update"
)

const (
	rootA          = "tofu/clusters/a/"
	leftBehindData = "testdata/left-behind"
)

// projectWith is a project on v0.2.0 with the files changed by edit.
func projectWith(t *testing.T, edit map[string]func(string) string) string {
	t.Helper()
	root := newProject(t, "v0.2.0", "a")
	files := map[string]string{}
	for f, change := range edit {
		files[f] = change(read(t, root, f))
	}
	commitFiles(t, root, files)
	return root
}

// ownOutput is an adopter's output whose value has the starter's old words.
const ownOutput = "\noutput \"own\" {\n  value = \"The DNS records the cluster needs: create them at your DNS provider.\"\n}\n"

func TestTheUpdateBringsTheStartersWords(t *testing.T) {
	t.Parallel()
	fresh := newProject(t, "v0.2.1", "a")
	want := read(t, fresh, "autark8s.yaml")
	older := strings.NewReplacer(
		"A section is optional, and keeps its built-in default when missing, except that a project with a cluster states dns.infra.zone and repo.url, and dns.acme_email for a Let's Encrypt issuer.", "Every section is optional: what is missing keeps its built-in default.",
		"has its own `dns.resolvers`.", "has its own `dns`.",
		"https://observability.<dns.infra.zone>.", "https://observability.<DNS_DOMAIN>.",
	)
	root := projectWith(t, map[string]func(string) string{
		"autark8s.yaml": func(s string) string {
			lines := slices.DeleteFunc(strings.SplitAfter(older.Replace(s), "\n"), func(l string) bool {
				return slices.ContainsFunc([]string{"infra.zone:", "infra.provider:", "acme_email:", "providers.<name>:", "zones.<zone>:"}, func(key string) bool { return strings.HasPrefix(l, "# dns."+key) }) || strings.HasPrefix(l, "# trust.roots:")
			})
			return strings.Join(lines, "")
		},
		rootA + "outputs.tf": func(s string) string {
			return strings.Replace(s, "records the cluster needs.", "records the cluster needs: create them at your DNS provider.", 1) + ownOutput
		},
		"AGENTS.md": func(s string) string {
			return strings.ReplaceAll(s, "/docs/v0.2/", "/docs/v0.1/") + "\nOurs: https://autark8s.org/docs/v0.1/runbooks/\n"
		},
	})
	updateToV021(t, root, "v0.2.0")

	comments := func(s string) string { head, _, _ := strings.Cut(s, "\ndns:"); return head }
	if got := read(t, root, "autark8s.yaml"); comments(got) != comments(want) {
		t.Errorf("autark8s.yaml starts:\n%s\nwant:\n%s", comments(got), comments(want))
	}
	if got, want := read(t, root, rootA+"outputs.tf"), read(t, fresh, rootA+"outputs.tf")+ownOutput; got != want {
		t.Errorf("outputs.tf:\n%s\nwant:\n%s", got, want)
	}
	if got, want := read(t, root, "AGENTS.md"), read(t, fresh, "AGENTS.md")+"\nOurs: https://autark8s.org/docs/v0.1/runbooks/\n"; got != want {
		t.Errorf("AGENTS.md:\n%s\nwant:\n%s", got, want)
	}
}

func TestTheUpdateExplainsMiseTomlOnce(t *testing.T) {
	t.Parallel()
	const tools, own = "# The tools the autark8s CLI runs are in .mise/autark8s.toml", "# Your own tools."
	root := newProject(t, "v0.2.0", "a")
	updateToV021(t, root, "v0.2.0")
	got := read(t, root, "mise.toml")
	if strings.Count(got, tools) != 1 || strings.Count(got, own) != 1 {
		t.Errorf("want each comment once:\n%s", got)
	}
	for _, step := range update.Registered()["v0.2.1"].Steps {
		if comment, ok := step.(update.AddComment); ok {
			if changed, err := comment.Apply(update.Env{Root: root}); err != nil || len(changed) > 0 {
				t.Errorf("a second run changed %v, %v", changed, err)
			}
		}
	}
}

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

// leftProviders are the root's versions.tf and lock with the providers v0.1's dns.tf used.
func leftProviders(t *testing.T, root string) map[string]string {
	t.Helper()
	const block = "  required_providers {\n"
	return map[string]string{
		rootA + "versions.tf":         strings.Replace(read(t, root, rootA+"versions.tf"), block, block+read(t, leftBehindData, "providers.txt"), 1),
		rootA + ".terraform.lock.hcl": read(t, leftBehindData, "before.lock.hcl"),
	}
}

func TestProvidersLeftByDNSTFGoWithTheirLocks(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.2.0", "a")
	want := read(t, root, rootA+"versions.tf")
	commitFiles(t, root, leftProviders(t, root))
	updateToV021(t, root, "v0.2.0")
	if got := read(t, root, rootA+"versions.tf"); got != want {
		t.Errorf("versions.tf:\n%s\nwant:\n%s", got, want)
	}
	if got := read(t, root, rootA+".terraform.lock.hcl"); got != read(t, leftBehindData, "after.lock.hcl") {
		t.Errorf("the lock:\n%s", got)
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

func TestALockWithWindowsLineEndingsLosesTheProvidersToo(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	_, lock := rootWithProviders(t, root)
	windows := func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }
	write(t, root, rootA+".terraform.lock.hcl", windows(lock))
	if _, err := (update.UnusedProviders{}).Apply(update.Env{Root: root}); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, root, rootA+".terraform.lock.hcl"), windows(read(t, leftBehindData, "after.lock.hcl")); got != want {
		t.Errorf("the lock:\n%q\nwant:\n%q", got, want)
	}
}

func TestAProviderARootMayUseIsKept(t *testing.T) {
	t.Parallel()
	shipped := read(t, leftBehindData, "providers.txt")
	const own = "resource \"aws_s3_bucket\" \"own\" {}\nresource \"azurerm_resource_group\" \"own\" {}\n"
	const ownJSON = `{"resource": {"aws_s3_bucket": {"own": {}}, "azurerm_resource_group": {"own": {}}}}`
	for name, change := range map[string]map[string]func(string) string{
		"dns.tf is there": {"dns.tf": func(string) string { return "locals {}\n" }},
		"another version": {"versions.tf": func(s string) string {
			return strings.NewReplacer("6.74.0", "6.80.0", "5.15.0", "5.16.0").Replace(s)
		}},
		"only the lock has it":       {"versions.tf": func(s string) string { return strings.Replace(s, shipped, "", 1) }},
		"another file names it":      {"own.tf": func(string) string { return own }},
		"a .tofu file names it":      {"own.tofu": func(string) string { return own }},
		"a .tf.json file names it":   {"own.tf.json": func(string) string { return ownJSON }},
		"a .tofu.json file names it": {"own.tofu.json": func(string) string { return ownJSON }},
		"dns.tofu is there":          {"dns.tofu": func(string) string { return "locals {}\n" }},
		"it is only in a text of theirs": {"versions.tf": func(s string) string {
			return strings.Replace(s, shipped, "", 1) + "\nlocals {\n  text = <<EOT\n" + shipped + "EOT\n}\n"
		}},
		"the lock was edited, and the other provider is used": {
			".terraform.lock.hcl": func(s string) string { return strings.Replace(s, "\n}\n", "\n} # keep\n", 1) },
			"own.tf":              func(string) string { return "resource \"azurerm_resource_group\" \"own\" {}\n" },
		},
		"the lock does not parse": {".terraform.lock.hcl": func(s string) string { return s + "provider {\n" }},
		"versions.tf configures it": {"versions.tf": func(s string) string {
			return s + "\nprovider \"aws\" {}\n\nprovider \"azurerm\" {\n  features {}\n}\n"
		}},
		"a module of the adopter's":  {"own.tf": func(string) string { return "module \"own\" {\n  source = \"./own\"\n}\n" }},
		"a file that does not parse": {"own.tf": func(string) string { return "module \"own\" {\n" }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := newProject(t, "v0.2.0", "a")
			files := leftProviders(t, root)
			for f, edit := range change {
				files[rootA+f] = edit(files[rootA+f])
			}
			commitFiles(t, root, files)
			if changed, err := (update.UnusedProviders{}).Apply(update.Env{Root: root}); err != nil || len(changed) > 0 {
				t.Errorf("changed %v, %v", changed, err)
			}
			for f, want := range files {
				if got := read(t, root, f); got != want {
					t.Errorf("%s:\n%s\nwant:\n%s", f, got, want)
				}
			}
		})
	}
}
