// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// DNSFile is a cluster root's dns.tf, which made the cluster's DNS before the project stated it.
type DNSFile struct {
	// Rel is its path, relative to the project's root.
	Rel string
	// Resources are its resource blocks' addresses, in the order it declares them.
	Resources []string
	// Data are its data blocks' addresses, in the order it declares them.
	Data []string
	// Moved are its moved blocks, each to one of Resources.
	Moved []Move
	// providers are the provider configurations it declares: each one's address in the state, by its name in the root.
	providers map[string]string
	// path is its path on disk.
	path string
	// projectRoot and cluster say whose root it is in.
	projectRoot, cluster string
}

// Move is a moved block of dns.tf.
type Move struct {
	// At is the block's file and line.
	At string
	// From and To are the addresses it moves a resource from and to.
	From, To string
}

// Remove deletes dns.tf; one already gone is no error.
func (f DNSFile) Remove() error {
	err := os.Remove(f.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// DNSFileRel is the project-relative path of the cluster's dns.tf; ok is false when the root has none.
func DNSFileRel(projectRoot, cluster string) (rel string, ok bool) {
	rel = filepath.ToSlash(filepath.Join(topology.TofuDir("", cluster), "dns.tf"))
	_, err := os.Stat(filepath.Join(projectRoot, rel))
	return rel, err == nil
}

// ReadDNSFile reads the cluster's dns.tf; ok is false when the root has none. It refuses a block it can't map to state
// addresses, another file of the root that names what dns.tf declares or, as an override file, redeclares it, and a
// root with files it doesn't read: dns.tofu and JSON configuration.
func ReadDNSFile(projectRoot, cluster string) (f DNSFile, ok bool, err error) {
	dir := topology.TofuDir("", cluster)
	f.Rel = filepath.ToSlash(filepath.Join(dir, "dns.tf"))
	f.path = filepath.Join(projectRoot, dir, "dns.tf")
	f.projectRoot, f.cluster = projectRoot, cluster
	src, err := os.ReadFile(f.path)
	if errors.Is(err, os.ErrNotExist) {
		return f, false, nil
	} else if err != nil {
		return f, false, err
	}
	declared, err := f.parse(src)
	if err != nil {
		return f, false, err
	}
	entries, err := os.ReadDir(filepath.Join(projectRoot, dir))
	if err != nil {
		return f, false, err
	}
	sources := map[string]string{}
	var refs, unread []string
	providers := false
	for _, entry := range entries {
		name := entry.Name()
		rel := filepath.ToSlash(filepath.Join(dir, name))
		switch {
		case entry.IsDir() || name == "dns.tf":
			continue
		}
		hcl, json := ConfigFile(name)
		if name == "dns.tofu" || json {
			unread = append(unread, rel)
			continue
		} else if !hcl {
			continue
		}
		src, err := os.ReadFile(filepath.Join(projectRoot, dir, name))
		if err != nil {
			return f, false, err
		}
		maps.Copy(sources, requiredSources(string(src)))
		found, err := declared.references(src, rel)
		if err != nil {
			return f, false, err
		}
		for _, r := range found {
			refs = append(refs, fmt.Sprintf("%s:%d %s %s", r.file, r.line, r.verb, r.name))
			providers = providers || strings.HasPrefix(r.name, "provider ")
		}
	}
	if len(unread) > 0 {
		return f, false, fmt.Errorf("sync takes %s off %s and deletes it, but the root holds files sync doesn't read, so it can't tell whether they use what dns.tf declares; "+
			"merge dns.tofu into dns.tf and write each JSON file as HCL, then run sync again:\n  %s",
			cluster, f.Rel, strings.Join(unread, "\n  "))
	}
	if len(refs) > 0 {
		fix := "remove each use"
		if providers {
			fix += "; for a provider, move its provider block, with what it reads from dns.tf, to another file instead"
		}
		return f, false, fmt.Errorf("sync takes %s off %s and deletes it, but other files use what it declares:\n  %s\n%s, then run sync again",
			cluster, f.Rel, strings.Join(refs, "\n  "), fix)
	}
	f.providers = map[string]string{}
	for name := range declared.providers {
		f.providers[name] = configAddress(name, sources)
	}
	return f, true, nil
}

// configExts are the extensions of the files OpenTofu takes a root's configuration and variables from; each may have .json after it.
var configExts = []string{".tf", ".tofu", ".tfvars"}

// ConfigFile says whether OpenTofu takes a root's configuration or variables from a file of that name, and in which language.
func ConfigFile(name string) (hcl, json bool) {
	stem, json := strings.CutSuffix(name, ".json")
	// OpenTofu skips hidden files, except the variables it loads by itself.
	if strings.HasPrefix(name, ".") && !strings.HasSuffix(stem, ".auto.tfvars") {
		return false, false
	}
	known := slices.Contains(configExts, filepath.Ext(stem))
	return known && !json, known && json
}

// declared is the set of names dns.tf declares: resources and data sources by address, locals and variables by name,
// and the provider configurations by name, with their alias after a dot.
type declared struct {
	resources, data, locals, variables, providers map[string]bool
}

// parse fills in the addresses dns.tf's src declares, and returns what it declares.
func (f *DNSFile) parse(src []byte) (declared, error) {
	filename := f.Rel
	d := declared{resources: map[string]bool{}, data: map[string]bool{}, locals: map[string]bool{}, variables: map[string]bool{}, providers: map[string]bool{}}
	file, diags := hclsyntax.ParseConfig(src, filename, hcl.InitialPos)
	if diags.HasErrors() {
		return d, fmt.Errorf("%s: %s", filename, diags.Error())
	}
	body, _ := file.Body.(*hclsyntax.Body)
	for _, block := range body.Blocks {
		at := fmt.Sprintf("%s:%d", filename, block.DefRange().Start.Line)
		switch block.Type {
		case "resource":
			if len(block.Labels) != 2 {
				return d, fmt.Errorf("%s: a resource block has %d labels, want type and name", at, len(block.Labels))
			}
			address := block.Labels[0] + "." + block.Labels[1]
			d.resources[address] = true
			f.Resources = append(f.Resources, address)
		case "moved":
			from, err := movedAddress(block, "from", at)
			if err != nil {
				return d, err
			}
			to, err := movedAddress(block, "to", at)
			if err != nil {
				return d, err
			}
			f.Moved = append(f.Moved, Move{At: at, From: from, To: to})
		case "provider":
			if len(block.Labels) != 1 {
				return d, fmt.Errorf("%s: a provider block has %d labels, want its name", at, len(block.Labels))
			}
			name, ok := providerName(block)
			if !ok {
				return d, fmt.Errorf("%s: a provider's alias is not a plain string", at)
			}
			d.providers[name] = true
		case "data":
			if len(block.Labels) != 2 {
				return d, fmt.Errorf("%s: a data block has %d labels, want type and name", at, len(block.Labels))
			}
			address := block.Labels[0] + "." + block.Labels[1]
			d.data[address] = true
			f.Data = append(f.Data, "data."+address)
		case "variable":
			if len(block.Labels) != 1 {
				return d, fmt.Errorf("%s: a variable block has %d labels, want its name", at, len(block.Labels))
			}
			d.variables[block.Labels[0]] = true
		case "locals":
			for name := range block.Body.Attributes {
				d.locals[name] = true
			}
		default:
			return d, fmt.Errorf("%s: sync can't take the %s block off dns.tf: move it to another file, or remove it, by hand", at, block.Type)
		}
	}
	for _, m := range f.Moved {
		if !d.resources[m.To] {
			return d, fmt.Errorf("%s: a moved block's to, %s, is not a resource dns.tf declares, so sync can't take it off dns.tf: move it to another file, or remove it, by hand", m.At, m.To)
		}
	}
	return d, nil
}

// providerName is a provider block's name, with its alias after a dot; ok is false when the alias is not a plain string.
func providerName(block *hclsyntax.Block) (string, bool) {
	attr, ok := block.Body.Attributes["alias"]
	if !ok {
		return block.Labels[0], true
	}
	alias, diags := attr.Expr.Value(nil)
	if diags.HasErrors() || alias.Type() != cty.String {
		return "", false
	}
	return block.Labels[0] + "." + alias.AsString(), true
}

// movedAddress is the static address a moved block's from or to names.
func movedAddress(block *hclsyntax.Block, name, at string) (string, error) {
	attr, ok := block.Body.Attributes[name]
	if !ok {
		return "", fmt.Errorf("%s: a moved block has no %s", at, name)
	}
	traversal, diags := hcl.AbsTraversalForExpr(attr.Expr)
	if diags.HasErrors() {
		return "", fmt.Errorf("%s: a moved block's %s: %s", at, name, diags.Error())
	}
	var b strings.Builder
	for _, step := range traversal {
		switch step := step.(type) {
		case hcl.TraverseRoot:
			b.WriteString(step.Name)
		case hcl.TraverseAttr:
			b.WriteString(".")
			b.WriteString(step.Name)
		case hcl.TraverseIndex:
			return "", fmt.Errorf("%s: a moved block's %s names an instance, which sync can't take off dns.tf: move it by hand", at, name)
		}
	}
	return b.String(), nil
}

// reference is a name one file uses, or redeclares in an override file, that dns.tf declared.
type reference struct {
	file string
	line int
	verb string
	name string
}

// name is what the first steps of t name, when they name something dns.tf declared. ok is false otherwise. A
// provider's name, aliased or not, counts only where bare names a provider configuration.
func (d declared) name(t hcl.Traversal, bare bool) (string, bool) {
	root := t.RootName()
	switch root {
	case "local", "var":
		members := d.variables
		if root == "local" {
			members = d.locals
		}
		if len(t) >= 2 {
			if name, ok := attrName(t[1]); ok && members[name] {
				return root + "." + name, true
			}
		}
	case "data":
		if len(t) >= 3 {
			kind, k := attrName(t[1])
			name, n := attrName(t[2])
			if k && n && d.data[kind+"."+name] {
				return "data." + kind + "." + name, true
			}
		}
	default:
		if len(t) == 1 && bare && d.providers[root] {
			return "provider " + root, true
		}
		if len(t) >= 2 {
			name, ok := attrName(t[1])
			if ok && d.resources[root+"."+name] {
				return root + "." + name, true
			}
			if ok && bare && d.providers[root+"."+name] {
				return "provider " + root + "." + name, true
			}
		}
	}
	return "", false
}

func attrName(step hcl.Traverser) (string, bool) {
	attr, ok := step.(hcl.TraverseAttr)
	return attr.Name, ok
}

// references parses one file of the root and returns what it names that dns.tf declared, each with its line.
func (d declared) references(src []byte, filename string) ([]reference, error) {
	file, diags := hclsyntax.ParseConfig(src, filename, hcl.InitialPos)
	if diags.HasErrors() {
		return nil, fmt.Errorf("%s: %s", filename, diags.Error())
	}
	var refs []reference
	body, _ := file.Body.(*hclsyntax.Body)
	if strings.HasSuffix(filename, ".tfvars") {
		for name, attr := range body.Attributes {
			if d.variables[name] {
				refs = append(refs, reference{filename, attr.SrcRange.Start.Line, "names", "var." + name})
			}
		}
	}
	base := strings.TrimSuffix(path.Base(filename), path.Ext(filename))
	if base == "override" || strings.HasSuffix(base, "_override") {
		refs = append(refs, d.redeclared(body, filename)...)
	}
	for _, block := range body.Blocks {
		if slices.Contains([]string{"resource", "data", "ephemeral"}, block.Type) && len(block.Labels) == 2 {
			// A resource with no provider argument takes the default configuration of the provider its type names.
			local, _, _ := strings.Cut(block.Labels[0], "_")
			if _, chosen := block.Body.Attributes["provider"]; !chosen && d.providers[local] {
				refs = append(refs, reference{filename, block.DefRange().Start.Line, "names", "provider " + local})
			}
		}
	}
	d.walk(body, filename, &refs)
	slices.SortFunc(refs, func(a, b reference) int { return cmp.Or(cmp.Compare(a.line, b.line), cmp.Compare(a.name, b.name)) })
	return refs, nil
}

// redeclared is each top-level block of an override file that redeclares what dns.tf declares, which OpenTofu merges
// into dns.tf's.
func (d declared) redeclared(body *hclsyntax.Body, filename string) []reference {
	var refs []reference
	for _, block := range body.Blocks {
		line := block.DefRange().Start.Line
		switch {
		case block.Type == "resource" && len(block.Labels) == 2 && d.resources[block.Labels[0]+"."+block.Labels[1]]:
			refs = append(refs, reference{filename, line, "redeclares", block.Labels[0] + "." + block.Labels[1]})
		case block.Type == "data" && len(block.Labels) == 2 && d.data[block.Labels[0]+"."+block.Labels[1]]:
			refs = append(refs, reference{filename, line, "redeclares", "data." + block.Labels[0] + "." + block.Labels[1]})
		case block.Type == "variable" && len(block.Labels) == 1 && d.variables[block.Labels[0]]:
			refs = append(refs, reference{filename, line, "redeclares", "var." + block.Labels[0]})
		case block.Type == "provider" && len(block.Labels) == 1:
			if name, ok := providerName(block); ok && d.providers[name] {
				refs = append(refs, reference{filename, line, "redeclares", "provider " + name})
			}
		case block.Type == "locals":
			for name, attr := range block.Body.Attributes {
				if d.locals[name] {
					refs = append(refs, reference{filename, attr.SrcRange.Start.Line, "redeclares", "local." + name})
				}
			}
		}
	}
	return refs
}

func (d declared) walk(body *hclsyntax.Body, filename string, refs *[]reference) {
	for _, attr := range body.Attributes {
		bare := attr.Name == "provider" || attr.Name == "providers"
		for _, t := range hclsyntax.Variables(attr.Expr) {
			if name, ok := d.name(t, bare); ok {
				*refs = append(*refs, reference{filename, t.SourceRange().Start.Line, "names", name})
			}
		}
	}
	for _, block := range body.Blocks {
		d.walk(block.Body, filename, refs)
	}
}
