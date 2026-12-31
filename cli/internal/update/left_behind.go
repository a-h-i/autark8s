// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// left_behind.go holds the steps that bring a project what v0.2.0's update did not.

package update

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/gitrepo"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/textfile"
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
	raw, err := textfile.Read(file)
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
	raw, err := textfile.Read(file)
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	docs, err := yamledit.Decode(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", projectFile, err)
	}
	if !wantsGitHubKeys(docs) {
		return nil, nil
	}
	lines := slices.Sorted(slices.Values(gitrepo.GitHubLines()))
	repo := yamledit.Get(docs[0].Content[0], "repo")
	if at, indent, err := yamledit.EndOfMapping(raw, repo); err == nil {
		pad := "\n" + strings.Repeat(" ", indent)
		block := pad + "known_hosts:" + pad + "  - " + strings.Join(lines, pad+"  - ")
		return []string{projectFile}, os.WriteFile(file, slices.Concat(raw[:at], []byte(block), raw[at:]), 0o644)
	}
	keys, err := yamledit.EnsureSeq(repo, "known_hosts")
	if err != nil {
		return nil, err
	}
	for _, line := range lines {
		keys.Content = append(keys.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: line})
	}
	out, err := yamledit.Encode(docs)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", projectFile, err)
	}
	return []string{projectFile}, os.WriteFile(file, out, 0o644)
}

func wantsGitHubKeys(docs []*yaml.Node) bool {
	if len(docs) == 0 || len(docs[0].Content) == 0 {
		return false
	}
	repo := yamledit.Get(docs[0].Content[0], "repo")
	if repo == nil || repo.Kind != yaml.MappingNode || yamledit.Get(repo, "known_hosts") != nil {
		return false
	}
	url, err := gitrepo.ParseURL(yamledit.Scalar(repo, "url"))
	return err == nil && url.SSH && url.IsGitHub()
}

// UnusedProviders takes the providers only v0.1's dns.tf used out of each cluster root that has no dns.tf any more, as tofu.FindUnusedProviders finds them.
type UnusedProviders struct{}

// Apply removes the providers and returns the files it changed.
func (UnusedProviders) Apply(env Env) ([]string, error) {
	files, err := fs.Glob(os.DirFS(env.Root), "tofu/clusters/*/versions.tf")
	if err != nil {
		return nil, err
	}
	var changed []string
	for _, versions := range files {
		unused, err := tofu.FindUnusedProviders(env.Root, path.Base(path.Dir(versions)))
		if err != nil {
			return changed, err
		}
		wrote, err := unused.Remove()
		for _, f := range wrote {
			changed = append(changed, f.Rel)
		}
		if err != nil {
			return changed, err
		}
	}
	return changed, nil
}
