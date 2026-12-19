// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// Removed is what dns.tf declares and what dns-removed.tf replaces it with.
type Removed struct {
	// Kept are dns.tf's provider and sops_file blocks, copied as written: a removed block forgets a resource whose
	// provider still needs configuring to read it.
	Kept []byte
	// Addresses are the resource addresses and moved-block sources to forget, in the order dns.tf declares them.
	Addresses []string
	// Declared is what dns.tf declares, which another file of the root may still name.
	Declared Declared
}

// Declared is the set of names dns.tf declares: resources and data sources by address, locals and variables by name.
type Declared struct {
	Resources map[string]bool
	Data      map[string]bool
	Locals    map[string]bool
	Variables map[string]bool
}

// ParseRemoved reads dns.tf and returns what it declares and what dns-removed.tf holds in its place.
func ParseRemoved(src []byte, filename string) (Removed, error) {
	file, diags := hclsyntax.ParseConfig(src, filename, hcl.InitialPos)
	if diags.HasErrors() {
		return Removed{}, fmt.Errorf("%s: %s", filename, diags.Error())
	}
	r := Removed{Declared: Declared{
		Resources: map[string]bool{}, Data: map[string]bool{}, Locals: map[string]bool{}, Variables: map[string]bool{},
	}}
	body, _ := file.Body.(*hclsyntax.Body)
	var keptBlocks []*hclsyntax.Block
	keptData := map[string]bool{}
	for _, block := range body.Blocks {
		switch block.Type {
		case "resource":
			if len(block.Labels) != 2 {
				return Removed{}, fmt.Errorf("%s: a resource block has %d labels, want type and name", filename, len(block.Labels))
			}
			address := block.Labels[0] + "." + block.Labels[1]
			r.Declared.Resources[address] = true
			r.Addresses = append(r.Addresses, address)
		case "moved":
			from, err := movedFrom(block, filename)
			if err != nil {
				return Removed{}, err
			}
			r.Addresses = append(r.Addresses, from)
		case "provider":
			r.Kept = appendKept(r.Kept, src, block.Range())
			keptBlocks = append(keptBlocks, block)
		case "data":
			if len(block.Labels) != 2 {
				return Removed{}, fmt.Errorf("%s: a data block has %d labels, want type and name", filename, len(block.Labels))
			}
			r.Declared.Data[block.Labels[0]+"."+block.Labels[1]] = true
			if block.Labels[0] == "sops_file" {
				r.Kept = appendKept(r.Kept, src, block.Range())
				keptBlocks = append(keptBlocks, block)
				keptData[block.Labels[0]+"."+block.Labels[1]] = true
			}
		case "variable":
			if len(block.Labels) == 1 {
				r.Declared.Variables[block.Labels[0]] = true
			}
		case "locals":
			for name := range block.Body.Attributes {
				r.Declared.Locals[name] = true
			}
		default:
			return Removed{}, fmt.Errorf("%s: a %s block is not something dns-removed.tf can forget: remove it, or move it to another file, by hand", filename, block.Type)
		}
	}
	// The kept blocks must not name what dns.tf declared and the removed blocks drop, or the forget can't plan.
	for _, block := range keptBlocks {
		var refs []Reference
		r.Declared.walk(block.Body, filename, &refs)
		for _, ref := range refs {
			if keptData[strings.TrimPrefix(ref.Name, "data.")] {
				continue
			}
			return Removed{}, fmt.Errorf("%s: the %s block names %s, which dns.tf declared and dns-removed.tf drops: keep it in dns-removed.tf, or drop the reference", filename, block.Type, ref.Name)
		}
	}
	return r, nil
}

// appendKept appends a block, as written, and a blank line after it.
func appendKept(kept, src []byte, r hcl.Range) []byte {
	kept = append(kept, src[r.Start.Byte:r.End.Byte]...)
	return append(kept, '\n')
}

// movedFrom is the static address a moved block's from names.
func movedFrom(block *hclsyntax.Block, filename string) (string, error) {
	attr, ok := block.Body.Attributes["from"]
	if !ok {
		return "", fmt.Errorf("%s: a moved block has no from", filename)
	}
	traversal, diags := hcl.AbsTraversalForExpr(attr.Expr)
	if diags.HasErrors() {
		return "", fmt.Errorf("%s: a moved block's from: %s", filename, diags.Error())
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
			return "", fmt.Errorf("%s: a moved block's from names an instance, which dns-removed.tf can't forget: move it by hand", filename)
		}
	}
	return b.String(), nil
}

// RemovedAddresses reads a dns-removed.tf file and returns the addresses its removed blocks forget.
func RemovedAddresses(src []byte, filename string) ([]string, error) {
	file, diags := hclsyntax.ParseConfig(src, filename, hcl.InitialPos)
	if diags.HasErrors() {
		return nil, fmt.Errorf("%s: %s", filename, diags.Error())
	}
	body, _ := file.Body.(*hclsyntax.Body)
	var addresses []string
	for _, block := range body.Blocks {
		if block.Type != "removed" {
			continue
		}
		from, err := movedFrom(block, filename)
		if err != nil {
			return nil, err
		}
		addresses = append(addresses, from)
	}
	return addresses, nil
}

// Render is dns-removed.tf: the blocks the forget needs, then a removed block for each address.
func (r Removed) Render() []byte {
	var b bytes.Buffer
	if len(r.Kept) > 0 {
		b.WriteString("# dns.tf's provider and its sops_file stay, so OpenTofu can read what the removed blocks forget.\n")
		b.Write(r.Kept)
		b.WriteString("\n")
	}
	for _, address := range r.Addresses {
		fmt.Fprintf(&b, "removed {\n  from = %s\n\n  lifecycle {\n    destroy = false\n  }\n}\n", address)
	}
	return b.Bytes()
}

// Reference is a name one file uses that dns.tf declared.
type Reference struct {
	File string
	Line int
	Name string
}

// Name is what the first steps of t name, when they name something dns.tf declared: a resource, data source, local or
// variable. ok is false otherwise.
func (d Declared) Name(t hcl.Traversal) (string, bool) {
	root := t.RootName()
	switch root {
	case "local", "var":
		if len(t) >= 2 {
			if name, ok := attrName(t[1]); ok && d.members(root)[name] {
				return root + "." + name, true
			}
		}
	case "data":
		if len(t) >= 3 {
			kind, k := attrName(t[1])
			name, n := attrName(t[2])
			if k && n && d.Data[kind+"."+name] {
				return "data." + kind + "." + name, true
			}
		}
	default:
		if len(t) >= 2 {
			if name, ok := attrName(t[1]); ok && d.Resources[root+"."+name] {
				return root + "." + name, true
			}
		}
	}
	return "", false
}

// members returns the declared locals or variables, by root name.
func (d Declared) members(root string) map[string]bool {
	if root == "local" {
		return d.Locals
	}
	return d.Variables
}

func attrName(step hcl.Traverser) (string, bool) {
	attr, ok := step.(hcl.TraverseAttr)
	return attr.Name, ok
}

// References parses one file of the root and returns what it names that dns.tf declared, each with its line.
func (d Declared) References(src []byte, filename string) ([]Reference, error) {
	file, diags := hclsyntax.ParseConfig(src, filename, hcl.InitialPos)
	if diags.HasErrors() {
		return nil, fmt.Errorf("%s: %s", filename, diags.Error())
	}
	var refs []Reference
	body, _ := file.Body.(*hclsyntax.Body)
	d.walk(body, filename, &refs)
	return refs, nil
}

func (d Declared) walk(body *hclsyntax.Body, filename string, refs *[]Reference) {
	for name, attr := range body.Attributes {
		// A *.tfvars assigns the variables at its top level.
		if d.Variables[name] {
			*refs = append(*refs, Reference{filename, attr.SrcRange.Start.Line, "var." + name})
		}
		d.check(attr.Expr, filename, refs)
	}
	for _, block := range body.Blocks {
		d.walk(block.Body, filename, refs)
	}
}

func (d Declared) check(expr hclsyntax.Expression, filename string, refs *[]Reference) {
	for _, t := range hclsyntax.Variables(expr) {
		if name, ok := d.Name(t); ok {
			*refs = append(*refs, Reference{filename, expr.Range().Start.Line, name})
		}
	}
}
