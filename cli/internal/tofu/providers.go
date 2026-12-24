// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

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

	"github.com/a-h-i/autark8s/cli/internal/atomicfile"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// UnusedProviders are the aws and azurerm providers a cluster root still states, as v0.1 wrote them for its dns.tf, and nothing uses.
type UnusedProviders struct {
	// Files are the files that state them, in the order Remove writes them.
	Files []ProviderFile
	// names are the unused providers.
	names []string
}

// Stranded is a resource the state holds beside dns.tf's own that loses its provider with dns.tf.
type Stranded struct {
	// Address is the resource's, and Provider the name of the provider it needs, with its alias after a dot.
	Address, Provider string
	// Configured is true when dns.tf alone configures the provider, and false when no file names it once dns.tf is gone.
	Configured bool
}

// Stranded finds the resources that lose their provider: a plan would fail or lack its settings. A data source is none: a plan drops
// one that no file declares without its provider.
func (f DNSFile) Stranded(in InState, unused UnusedProviders) []Stranded {
	needs := map[string]Stranded{}
	for _, name := range unused.names {
		needs[configAddress(name, nil)] = Stranded{Provider: name}
	}
	for name, address := range f.providers {
		needs[address] = Stranded{Provider: name, Configured: true}
	}
	var out []Stranded
	for _, res := range in.others {
		if !res.managed {
			continue
		}
		for _, provider := range res.providers {
			if s, ok := needs[eachKey.ReplaceAllString(provider, "$1")]; ok {
				s.Address = res.address
				out = append(out, s)
				break
			}
		}
	}
	return out
}

// eachKey is the key of one configuration of an aliased provider with for_each, at the end of its address in the state.
var eachKey = regexp.MustCompile(`(\]\.[^."\[\]]+)\["?.*$`)

// configAddress is a provider configuration's address in the state, from its name in the root and the sources the root's
// files give for the providers' names.
func configAddress(name string, sources map[string]string) string {
	local, alias, aliased := strings.Cut(name, ".")
	source := sources[local]
	if source == "" {
		source = "hashicorp/" + local
	}
	if strings.Count(source, "/") < 2 {
		source = "registry.opentofu.org/" + source
	}
	address := `provider["` + strings.ToLower(source) + `"]`
	if aliased {
		address += "." + alias
	}
	return address
}

// requiredSources are the sources a file's required_providers give, by the providers' names; none for a file that does not parse.
func requiredSources(text string) map[string]string {
	sources := map[string]string{}
	body, ok := parseHCL(text)
	if !ok {
		return sources
	}
	for _, block := range body.Blocks {
		if block.Type != "terraform" {
			continue
		}
		for _, required := range block.Body.Blocks {
			if required.Type != "required_providers" {
				continue
			}
			for name, entry := range required.Body.Attributes {
				value, diags := entry.Expr.Value(nil)
				if diags.HasErrors() || !value.Type().IsObjectType() || !value.Type().HasAttribute("source") {
					continue
				}
				if source := value.GetAttr("source"); source.Type() == cty.String && source.IsKnown() && !source.IsNull() {
					sources[name] = source.AsString()
				}
			}
		}
	}
	return sources
}

// ProviderFile is a file of the root that states unused providers.
type ProviderFile struct {
	// Rel is its path, relative to the project's root.
	Rel string
	// Names are the unused providers it states.
	Names []string
	// path is its path on disk, and without what it says once they are out.
	path, without string
}

// Remove takes the providers out and returns the files it wrote. The lock goes first: a run that stops after it leaves the block that
// makes the next run finish.
func (u UnusedProviders) Remove() ([]ProviderFile, error) {
	for i, f := range u.Files {
		info, err := os.Stat(f.path)
		if err != nil {
			return u.Files[:i], err
		}
		if err := atomicfile.Write(f.path, []byte(f.without), info.Mode().Perm()); err != nil {
			return u.Files[:i], err
		}
	}
	return u.Files, nil
}

// dnsProviders are the providers' blocks in versions.tf as v0.1 ships them.
var dnsProviders = map[string]string{
	"aws":     "    aws = {\n      source  = \"hashicorp/aws\"\n      version = \"6.74.0\"\n    }\n",
	"azurerm": "    azurerm = {\n      source  = \"hashicorp/azurerm\"\n      version = \"5.15.0\"\n    }\n",
}

const providerLock = ".terraform.lock.hcl"

// FindUnusedProviders finds them in a root that has no dns.tf any more. It leaves a block that was changed, a provider another part of
// the root names, and a whole root that has a module that is not the platform's, JSON configuration, a file that does not parse, text
// beside such a provider's lock entry, or a versions.tf or lock that is a link or another root's too. A lock entry goes with its
// provider, an adopter's edits in it included.
func FindUnusedProviders(projectRoot, cluster string) (UnusedProviders, error) {
	return findUnused(projectRoot, cluster, false)
}

// UnusedProviders finds them as FindUnusedProviders does, in the root f is about to leave. A provider in the lock that no file states
// goes too: an init locks what f implies when versions.tf no longer states it.
func (f DNSFile) UnusedProviders() (UnusedProviders, error) {
	return findUnused(f.projectRoot, f.cluster, true)
}

// findUnused finds the unused providers; leaving says that the root's dns.tf is about to go.
func findUnused(projectRoot, cluster string, leaving bool) (UnusedProviders, error) {
	rel := filepath.ToSlash(topology.TofuDir("", cluster))
	dir := filepath.Join(projectRoot, filepath.FromSlash(rel))
	if shared, err := sharesFiles(projectRoot, rel); err != nil || shared {
		return UnusedProviders{}, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, "versions.tf"))
	if os.IsNotExist(err) {
		return UnusedProviders{}, nil
	} else if err != nil {
		return UnusedProviders{}, err
	}
	others, ok, err := otherConfig(dir, leaving)
	if err != nil || !ok {
		return UnusedProviders{}, err
	}
	left, stated, unused := string(raw), []string(nil), []string(nil)
	for _, name := range []string{"aws", "azurerm"} {
		without, ok := withoutProvider(left, name)
		if !ok && !leaving {
			continue
		} else if !ok {
			without = left
		}
		if regexp.MustCompile(`\b` + name + `(\b|_)`).MatchString(without + others) {
			continue
		}
		if unused = append(unused, name); ok {
			left, stated = without, append(stated, name)
		}
	}
	if len(unused) == 0 {
		return UnusedProviders{}, nil
	}
	lock, err := os.ReadFile(filepath.Join(dir, providerLock))
	if err != nil && !os.IsNotExist(err) {
		return UnusedProviders{}, err
	}
	unlocked, locked, ok := withoutLocks(string(lock), unused)
	if !ok {
		return UnusedProviders{}, nil
	}
	u := UnusedProviders{names: unused}
	if len(locked) > 0 {
		u.Files = append(u.Files, ProviderFile{rel + "/" + providerLock, locked, filepath.Join(dir, providerLock), unlocked})
	}
	if len(stated) > 0 {
		u.Files = append(u.Files, ProviderFile{rel + "/versions.tf", stated, filepath.Join(dir, "versions.tf"), left})
	}
	return u, nil
}

// sharesFiles says whether the versions.tf or the lock of the root at rel is a link, or the same file as another cluster root's.
func sharesFiles(projectRoot, rel string) (bool, error) {
	all, err := fs.Glob(os.DirFS(projectRoot), path.Dir(rel)+"/*/versions.tf")
	if err != nil {
		return false, err
	}
	for _, name := range []string{"versions.tf", providerLock} {
		at := func(root string) string { return filepath.Join(projectRoot, filepath.FromSlash(root), name) }
		own, err := os.Lstat(at(rel))
		if os.IsNotExist(err) {
			continue
		} else if err != nil {
			return false, err
		}
		if own.Mode()&os.ModeSymlink != 0 {
			return true, nil
		}
		for _, versions := range all {
			other := path.Dir(versions)
			if info, err := os.Stat(at(other)); other != rel && err == nil && os.SameFile(own, info) {
				return true, nil
			}
		}
	}
	return false, nil
}

// otherConfig returns what the root's files other than versions.tf say, and false when the root is one to leave alone: one with a
// dns.tf is, unless that is leaving.
func otherConfig(dir string, dnsLeaves bool) (string, bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false, err
	}
	var text strings.Builder
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || name == "dns.tf" && dnsLeaves {
			continue
		}
		asHCL, asJSON := ConfigFile(name)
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

// withoutLocks returns the lock file without the providers, and those it held. ok is false when it does not parse or one of them shares a line with something else.
func withoutLocks(lock string, names []string) (without string, held []string, ok bool) {
	body, ok := parseHCL(lock)
	if !ok {
		return lock, nil, false
	}
	for _, block := range slices.Backward(body.Blocks) {
		if block.Type != "provider" || len(block.Labels) != 1 {
			continue
		}
		name := strings.TrimPrefix(block.Labels[0], "registry.opentofu.org/hashicorp/")
		if !slices.Contains(names, name) {
			continue
		}
		start, end := linesOf(lock, block.Range())
		if strings.TrimSpace(lock[start:end]) != lock[block.Range().Start.Byte:block.Range().End.Byte] {
			return lock, nil, false
		}
		// The empty line that sets it off goes too: the one below, or above the last block.
		if below := emptyLine.FindString(lock[end:]); below != "" {
			end += len(below)
		} else if above := strings.TrimRight(lock[:start], "\r\n"); end == len(lock) && above != "" {
			start = len(above) + len(emptyLine.FindString(lock[len(above):]))
		}
		lock, held = lock[:start]+lock[end:], append(held, name)
	}
	slices.Sort(held)
	return lock, held, true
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
