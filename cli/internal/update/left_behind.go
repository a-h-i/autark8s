// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// left_behind.go holds the steps that bring a project what v0.2.0's update did not.

package update

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/gitrepo"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// leftBehind brings the starters' words as v0.2.0 ships them, GitHub's host keys, and takes out the providers only a deleted dns.tf used.
var leftBehind = []Step{
	RenameText{Path: "AGENTS.md", Pairs: slices.Concat(docsLinks("v0.0"), docsLinks("v0.1"))},
	RenameText{Path: projectFile, Pairs: [][2]string{
		{"# The project's settings. Every section is optional: what is missing keeps its built-in default.\n",
			"# The project's settings. A section is optional, and keeps its built-in default when missing, except that a project with a cluster states dns.infra.zone and repo.url, and dns.acme_email for a Let's Encrypt issuer.\n"},
		{"# dns.default.cluster: the resolvers every node of every cluster asks, unless its cluster file has its own `dns`.\n",
			"# dns.default.cluster: the resolvers every node of every cluster asks, unless its cluster file has its own `dns.resolvers`.\n" +
				"# dns.infra.zone: the domain every cluster's names are under, <cluster>.<zone>: `autark8s cluster sync` writes it to each cluster as DNS_DOMAIN. Set yours before a cluster is made.\n" +
				"# dns.infra.provider: the provider `autark8s cluster sync` makes each cluster's infra zone and the API's record at; without one, you make the API's record.\n" +
				"# dns.acme_email: the address Let's Encrypt writes to about the account and its certificates; `autark8s cluster sync` writes it to each cluster as ACME_EMAIL. Needed by a cluster with a Let's Encrypt issuer.\n" +
				"# dns.providers.<name>: a DNS provider, one account: its driver, autark8s-dns-<driver> pinned in mise.toml, the driver's settings, and its credentials file in dns/.\n" +
				"# dns.zones.<zone>: an app zone, which a cluster's dns.app_zones names, and its provider; with a parent, `autark8s cluster sync` makes it and delegates it from the parent.\n"},
		{"# observability.base_remote_url: where hosts and clusters send metrics, logs and traces; unset, https://observability.<DNS_DOMAIN>.\n",
			"# observability.base_remote_url: where hosts and clusters send metrics, logs and traces; unset, https://observability.<dns.infra.zone>.\n" +
				"# trust.roots: PEM files of the private CA roots every cluster's nodes trust, each a path from the project's root; a running cluster's API servers need a restart (docs/project/talos.md).\n"},
	}},
	AddComment{Path: miseFile, After: "# The tools this project runs, pinned. Install them with `mise install`; after a change here, run `mise lock`.",
		Comment: "# The tools the autark8s CLI runs are in .mise/autark8s.toml, which `autark8s update` writes."},
	AddComment{Path: miseFile, After: "[tools]", Comment: "# Your own tools. A tool pinned here wins over the release's pin in .mise/autark8s.toml."},
	RenameText{Path: "tofu/clusters/*/outputs.tf", Pairs: [][2]string{
		{`description = "The DNS records the cluster needs: create them at your DNS provider."`, `description = "The DNS records the cluster needs."`},
	}},
	GitHubHostKeys{},
	UnusedProviders{},
}

// docsLinks moves the starter's links to the website from an older line's pages to v0.2's.
func docsLinks(line string) [][2]string {
	var out [][2]string
	for _, link := range [][2]string{
		{"the website", ""}, {"the runbooks", "runbooks/"}, {"the procedures", "procedures/"},
		{"troubleshooting", "troubleshooting/"}, {"the project's files", "project/topology/"},
	} {
		to := func(line string) string { return "[" + link[0] + "](" + release.DocsURL(line) + "/" + link[1] + ")" }
		out = append(out, [2]string{to(line), to("v0.2")})
	}
	return out
}

// AddComment adds the line Comment below the first line that is After, in a file that lacks the comment and may be missing.
type AddComment struct{ Path, After, Comment string }

// Apply adds the comment and returns the file when it did.
func (c AddComment) Apply(env Env) ([]string, error) {
	file := filepath.Join(env.Root, filepath.FromSlash(c.Path))
	raw, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	lines := strings.Split(string(raw), "\n")
	at := slices.Index(lines, c.After)
	if at < 0 || slices.Contains(lines, c.Comment) {
		return nil, nil
	}
	return []string{c.Path}, os.WriteFile(file, []byte(strings.Join(slices.Insert(lines, at+1, c.Comment), "\n")), 0o644)
}

// GitHubHostKeys writes GitHub's host keys, sorted as `autark8s repo set` does, to repo.known_hosts of a project whose repository is on github.com over SSH and that has none.
type GitHubHostKeys struct{}

// Apply adds the keys and returns the project file when it did.
func (GitHubHostKeys) Apply(env Env) ([]string, error) {
	file := filepath.Join(env.Root, projectFile)
	docs, err := yamledit.Read(file)
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if !wantsGitHubKeys(docs) {
		return nil, nil
	}
	return []string{projectFile}, yamledit.Edit(file, func(docs []*yaml.Node) (bool, error) {
		keys, err := yamledit.EnsureSeq(yamledit.Get(docs[0].Content[0], "repo"), "known_hosts")
		if err != nil {
			return false, err
		}
		for _, line := range slices.Sorted(slices.Values(gitrepo.GitHubLines())) {
			keys.Content = append(keys.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: line})
		}
		return true, nil
	})
}

func wantsGitHubKeys(docs []*yaml.Node) bool {
	if len(docs[0].Content) == 0 {
		return false
	}
	repo := yamledit.Get(docs[0].Content[0], "repo")
	if repo == nil || repo.Kind != yaml.MappingNode || yamledit.Get(repo, "known_hosts") != nil {
		return false
	}
	url, err := gitrepo.ParseURL(yamledit.Scalar(repo, "url"))
	return err == nil && url.SSH && url.IsGitHub()
}

// UnusedProviders takes the aws and azurerm providers v0.1's dns.tf used, with their locks, out of a cluster root that has no dns.tf
// any more. It leaves a block that was changed, a provider another part of the root names, and a whole root that has a module that is
// not the platform's, JSON configuration, a file that does not parse, text beside such a provider's lock entry, or a versions.tf or
// lock that is a link or another root's too. A lock entry goes with its provider, an adopter's edits in it included.
type UnusedProviders struct{}

// dnsProviders are the providers' blocks in versions.tf as v0.1 ships them.
var dnsProviders = map[string]string{
	"aws":     "    aws = {\n      source  = \"hashicorp/aws\"\n      version = \"6.74.0\"\n    }\n",
	"azurerm": "    azurerm = {\n      source  = \"hashicorp/azurerm\"\n      version = \"5.15.0\"\n    }\n",
}

const providerLock = ".terraform.lock.hcl"

// Apply removes the blocks and returns the files it changed.
func (UnusedProviders) Apply(env Env) ([]string, error) {
	files, err := fs.Glob(os.DirFS(env.Root), "tofu/clusters/*/versions.tf")
	if err != nil {
		return nil, err
	}
	var changed []string
	for _, versions := range files {
		if shared, err := sharesFiles(env.Root, versions, files); err != nil {
			return changed, err
		} else if shared {
			continue
		}
		wrote, err := removeUnusedProviders(env.Root, path.Dir(versions))
		changed = append(changed, wrote...)
		if err != nil {
			return changed, err
		}
	}
	return changed, nil
}

// sharesFiles says whether the versions.tf or the lock beside it is a link, or the same file as that of another root in all.
func sharesFiles(project, versions string, all []string) (bool, error) {
	for _, name := range []string{"versions.tf", providerLock} {
		at := func(versions string) string {
			return filepath.Join(project, filepath.FromSlash(path.Dir(versions)), name)
		}
		own, err := os.Lstat(at(versions))
		if os.IsNotExist(err) {
			continue
		} else if err != nil {
			return false, err
		}
		if own.Mode()&os.ModeSymlink != 0 {
			return true, nil
		}
		for _, other := range all {
			if info, err := os.Stat(at(other)); other != versions && err == nil && os.SameFile(own, info) {
				return true, nil
			}
		}
	}
	return false, nil
}

// removeUnusedProviders takes the providers out of the root at rel and returns the files it wrote.
func removeUnusedProviders(project, rel string) ([]string, error) {
	dir := filepath.Join(project, filepath.FromSlash(rel))
	raw, err := os.ReadFile(filepath.Join(dir, "versions.tf"))
	if err != nil {
		return nil, err
	}
	others, ok, err := otherConfig(dir)
	if err != nil || !ok {
		return nil, err
	}
	left, removed := string(raw), []string(nil)
	for _, name := range []string{"aws", "azurerm"} {
		without, ok := withoutProvider(left, name)
		if ok && !regexp.MustCompile(`\b`+name+`(\b|_)`).MatchString(without+others) {
			left, removed = without, append(removed, name)
		}
	}
	if len(removed) == 0 {
		return nil, nil
	}
	lock, err := os.ReadFile(filepath.Join(dir, providerLock))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	unlocked, ok := withoutLocks(string(lock), removed)
	if !ok {
		return nil, nil
	}
	// The lock goes first: a run that stops after it leaves the block that makes the next run finish.
	var wrote []string
	for _, f := range []struct{ name, was, is string }{{providerLock, string(lock), unlocked}, {"versions.tf", string(raw), left}} {
		if f.is == f.was {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, f.name), []byte(f.is), 0o644); err != nil {
			return wrote, err
		}
		wrote = append(wrote, rel+"/"+f.name)
	}
	return wrote, nil
}

// otherConfig returns what the root's files other than versions.tf say, and false when the root is one to leave alone.
func otherConfig(dir string) (string, bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false, err
	}
	var text strings.Builder
	for _, entry := range entries {
		name := entry.Name()
		asHCL, asJSON := tofu.ConfigFile(name)
		if asJSON || name == "dns.tf" || name == "dns.tofu" {
			return "", false, nil
		} else if !asHCL {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return "", false, err
		}
		if name != "versions.tf" {
			text.Write(raw)
		}
		body, ok := parseHCL(string(raw))
		if !ok {
			return "", false, nil
		}
		for _, block := range body.Blocks {
			if block.Type == "module" && !ofPlatform(block) {
				return "", false, nil
			}
		}
	}
	return text.String(), true, nil
}

func parseHCL(text string) (*hclsyntax.Body, bool) {
	file, diags := hclsyntax.ParseConfig([]byte(text), "", hcl.InitialPos)
	if diags.HasErrors() {
		return nil, false
	}
	body, ok := file.Body.(*hclsyntax.Body)
	return body, ok
}

// withoutProvider returns versions.tf without the provider's entry in required_providers, and false when it has none as v0.1 ships it.
func withoutProvider(versions, name string) (string, bool) {
	body, ok := parseHCL(versions)
	if !ok {
		return versions, false
	}
	for _, block := range body.Blocks {
		if block.Type != "terraform" {
			continue
		}
		for _, required := range block.Body.Blocks {
			entry, ok := required.Body.Attributes[name]
			if required.Type != "required_providers" || !ok {
				continue
			}
			start, end := linesOf(versions, entry.SrcRange)
			return versions[:start] + versions[end:], versions[start:end] == dnsProviders[name]
		}
	}
	return versions, false
}

// withoutLocks returns the lock file without the providers, and false when it does not parse or one of them shares a line with something else.
func withoutLocks(lock string, names []string) (string, bool) {
	body, ok := parseHCL(lock)
	if !ok {
		return lock, false
	}
	for _, block := range slices.Backward(body.Blocks) {
		if block.Type != "provider" || len(block.Labels) != 1 || !slices.Contains(names, strings.TrimPrefix(block.Labels[0], "registry.opentofu.org/hashicorp/")) {
			continue
		}
		start, end := linesOf(lock, block.Range())
		if strings.TrimSpace(lock[start:end]) != lock[block.Range().Start.Byte:block.Range().End.Byte] {
			return lock, false
		}
		// The empty line that sets it off goes too: the one below, or above the last block.
		if below := emptyLine.FindString(lock[end:]); below != "" {
			end += len(below)
		} else if above := strings.TrimRight(lock[:start], "\r\n"); end == len(lock) && above != "" {
			start = len(above) + len(emptyLine.FindString(lock[len(above):]))
		}
		lock = lock[:start] + lock[end:]
	}
	return lock, true
}

var emptyLine = regexp.MustCompile(`^\r?\n`)

// linesOf is where the lines the range is on start and end in text.
func linesOf(text string, r hcl.Range) (start, end int) {
	start = strings.LastIndexByte(text[:r.Start.Byte], '\n') + 1
	if at := strings.IndexByte(text[r.End.Byte:], '\n'); at >= 0 {
		return start, r.End.Byte + at + 1
	}
	return start, len(text)
}

// ofPlatform says whether the module's source is the platform's modules on ghcr.io.
func ofPlatform(module *hclsyntax.Block) bool {
	source, ok := module.Body.Attributes["source"]
	if !ok {
		return false
	}
	value, diags := source.Expr.Value(nil)
	if diags.HasErrors() || value.Type() != cty.String || !value.IsKnown() || value.IsNull() {
		return false
	}
	address := value.AsString()
	return strings.HasPrefix(address, release.ModuleArtifact+"?") || strings.HasPrefix(address, release.ModuleArtifact+"//")
}
