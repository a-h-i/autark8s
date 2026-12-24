// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package update_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/gitrepo"
	"github.com/a-h-i/autark8s/cli/internal/update"
)

const (
	awsProvider = `    aws = {
      source  = "hashicorp/aws"
      version = "6.74.0"
    }
`
	azureProvider = `    azurerm = {
      source  = "hashicorp/azurerm"
      version = "5.15.0"
    }
`
	awsLock = `provider "registry.opentofu.org/hashicorp/aws" {
  version     = "6.74.0"
  constraints = "6.74.0"
  hashes = [
    "h1:aaaa=",
  ]
}
`
	azureLock = `provider "registry.opentofu.org/hashicorp/azurerm" {
  version     = "5.15.0"
  constraints = "5.15.0"
  hashes = [
    "h1:bbbb=",
  ]
}
`
	talosLock = `# This file is maintained automatically by "tofu init".

provider "registry.opentofu.org/siderolabs/talos" {
  version = "0.12.0"
}
`
	rootA = "tofu/clusters/a/"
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
			return strings.Replace(s, "records the cluster needs.", "records the cluster needs: create them at your DNS provider.", 1)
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
	if got, want := read(t, root, rootA+"outputs.tf"), read(t, fresh, rootA+"outputs.tf"); got != want {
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

// leftProviders puts the providers v0.1's dns.tf used in a versions.tf and in a lock.
func leftProviders(versions string) string {
	return strings.Replace(versions, "  required_providers {\n", "  required_providers {\n"+awsProvider+azureProvider, 1)
}

func TestProvidersLeftByDNSTFGoWithTheirLocks(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.2.0", "a")
	want := read(t, root, rootA+"versions.tf")
	commitFiles(t, root, map[string]string{
		rootA + "versions.tf":         leftProviders(want),
		rootA + ".terraform.lock.hcl": awsLock + "\n" + azureLock + "\n" + talosLock,
	})
	updateToV021(t, root, "v0.2.0")
	if got := read(t, root, rootA+"versions.tf"); got != want {
		t.Errorf("versions.tf:\n%s\nwant:\n%s", got, want)
	}
	if got := read(t, root, rootA+".terraform.lock.hcl"); got != talosLock {
		t.Errorf("the lock:\n%s\nwant:\n%s", got, talosLock)
	}
}

func TestAProviderARootMayUseIsKept(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]map[string]func(string) string{
		"dns.tf is there": {"dns.tf": func(string) string { return "locals {}\n" }},
		"another version": {"versions.tf": func(s string) string {
			return strings.NewReplacer("6.74.0", "6.80.0", "5.15.0", "5.16.0").Replace(s)
		}},
		"another file names it": {"own.tf": func(string) string {
			return "resource \"aws_s3_bucket\" \"own\" {}\nresource \"azurerm_resource_group\" \"own\" {}\n"
		}},
		"versions.tf configures it": {"versions.tf": func(s string) string {
			return s + "\nprovider \"aws\" {}\n\nprovider \"azurerm\" {\n  features {}\n}\n"
		}},
		"a module of the adopter's":  {"own.tf": func(string) string { return "module \"own\" {\n  source = \"./own\"\n}\n" }},
		"a file that does not parse": {"own.tf": func(string) string { return "module \"own\" {\n" }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := newProject(t, "v0.2.0", "a")
			files := map[string]string{
				rootA + "versions.tf":         leftProviders(read(t, root, rootA+"versions.tf")),
				rootA + ".terraform.lock.hcl": awsLock + "\n" + azureLock + "\n" + talosLock,
			}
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
