// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package update

import (
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

const (
	rootA          = "tofu/clusters/a/"
	leftBehindData = "../../internal/update/testdata/left-behind"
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

// leftProviders are the root's versions.tf and lock with the providers v0.1's dns.tf used.
func leftProviders(t *testing.T, root string) map[string]string {
	t.Helper()
	const block = "  required_providers {\n"
	return map[string]string{
		rootA + "versions.tf":         strings.Replace(read(t, root, rootA+"versions.tf"), block, block+read(t, leftBehindData, "providers.txt"), 1),
		rootA + ".terraform.lock.hcl": read(t, leftBehindData, "before.lock.hcl"),
	}
}

// ownOutput is an adopter's output whose value has the starter's old words.
const ownOutput = "\noutput \"own\" {\n  value = \"The DNS records the cluster needs: create them at your DNS provider.\"\n}\n"

func TestTheUpdateBringsTheStartersWords(t *testing.T) {
	t.Parallel()
	const ownLink = "\nOurs: https://autark8s.org/docs/v0.1/runbooks/\n"
	left := func(file string) string { return read(t, leftBehindData, file) }
	root := projectWith(t, map[string]func(string) string{
		"autark8s.yaml": func(s string) string {
			return left("before.autark8s.yaml") + s[strings.Index(s, "\ndns:")+1:]
		},
		rootA + "outputs.tf": func(string) string { return left("before.outputs.tf") + ownOutput },
		"AGENTS.md":          func(string) string { return left("before.agents.txt") + ownLink },
	})
	updateToV021(t, root, "v0.2.0")

	header, _, _ := strings.Cut(read(t, root, "autark8s.yaml"), "dns:\n")
	for file, texts := range map[string][2]string{
		"autark8s.yaml":      {header, left("after.autark8s.yaml")},
		rootA + "outputs.tf": {read(t, root, rootA+"outputs.tf"), left("after.outputs.tf") + ownOutput},
		"AGENTS.md":          {read(t, root, "AGENTS.md"), left("after.agents.txt") + ownLink},
	} {
		if got, want := texts[0], texts[1]; got != want {
			t.Errorf("%s:\n%s\nwant:\n%s", file, got, want)
		}
	}
}

func TestANewProjectHasTheWordsTheUpdateToV021Brings(t *testing.T) {
	t.Parallel()
	fresh := newProject(t, "v0.2.1", "a")
	// A new project's AGENTS.md has the words of v0.3.0 too.
	later := t.TempDir()
	write(t, later, "AGENTS.md", read(t, leftBehindData, "after.agents.txt"))
	for _, step := range update.Registered()["v0.3.0"].Steps {
		if rename, ok := step.(update.RenameText); ok && rename.Path == "AGENTS.md" {
			if _, err := rename.Apply(update.Env{Root: later}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for file, got := range map[string]string{
		"after.outputs.tf": read(t, fresh, rootA+"outputs.tf"), "after.agents.txt": read(t, fresh, "AGENTS.md"),
	} {
		want := read(t, leftBehindData, file)
		if file == "after.agents.txt" {
			want = read(t, later, "AGENTS.md")
		}
		if got != want {
			t.Errorf("%s, in a new project:\n%s\nwant:\n%s", file, got, want)
		}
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
		"a hidden tfvars names it":   {".own.auto.tfvars": func(string) string { return "own = [\"aws_x\", \"azurerm_x\"]\n" }},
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
