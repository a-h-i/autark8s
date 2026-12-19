// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// dns_removed.go holds the step that moves each cluster's OpenTofu root off dns.tf.

package update

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/a-h-i/autark8s/cli/internal/tofu"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// DNSRemoved writes dns-removed.tf, which forgets the resources dns.tf made, and deletes dns.tf, in one commit. A file
// of the root that still names what dns.tf declared stops the update.
type DNSRemoved struct{}

// Apply moves each cluster's root: dns-removed.tf written, dns.tf gone. The two never part: dns.tf gone without the
// removed blocks destroys the zones. It validates every root before it changes any, so a later root's error changes
// nothing.
func (DNSRemoved) Apply(env Env) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(topology.TofuDir(env.Root, "*"), "dns.tf"))
	if err != nil {
		return nil, err
	}
	type cluster struct {
		f       string
		name    string
		rel     string
		removed tofu.Removed
	}
	var clusters []cluster
	var stopped []Unsettled
	declared := tofu.Declared{Resources: map[string]bool{}, Data: map[string]bool{}, Locals: map[string]bool{}, Variables: map[string]bool{}}
	for _, f := range files {
		c := cluster{f: f, name: filepath.Base(filepath.Dir(f))}
		c.rel = filepath.ToSlash(filepath.Join(topology.TofuDir("", c.name), "dns.tf"))
		src, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		if c.removed, err = tofu.ParseRemoved(src, c.rel); err != nil {
			return nil, err
		}
		mergeDeclared(&declared, c.removed.Declared)
		refs, err := dnsReferences(env.Root, c.name, c.removed.Declared)
		if err != nil {
			return nil, err
		}
		for _, r := range refs {
			stopped = append(stopped, Unsettled{File: r.File, Why: fmt.Sprintf("names %s (line %d), which dns.tf declared: remove the use", r.Name, r.Line)})
		}
		clusters = append(clusters, c)
	}
	var changed []string
	for _, c := range clusters {
		if err := os.WriteFile(filepath.Join(filepath.Dir(c.f), "dns-removed.tf"), c.removed.Render(), 0o644); err != nil {
			return changed, err
		}
		if err := os.Remove(c.f); err != nil {
			return changed, err
		}
		changed = append(changed, c.rel, filepath.ToSlash(filepath.Join(topology.TofuDir("", c.name), "dns-removed.tf")))
	}
	if len(stopped) > 0 {
		return changed, &Stop{Files: stopped, Declared: &declared}
	}
	return changed, nil
}

// mergeDeclared adds what other declares to d.
func mergeDeclared(d *tofu.Declared, other tofu.Declared) {
	for k := range other.Resources {
		d.Resources[k] = true
	}
	for k := range other.Data {
		d.Data[k] = true
	}
	for k := range other.Locals {
		d.Locals[k] = true
	}
	for k := range other.Variables {
		d.Variables[k] = true
	}
}

// dnsReferences lists what the root's other files name that dns.tf declared.
func dnsReferences(root, cluster string, declared tofu.Declared) ([]tofu.Reference, error) {
	dir := topology.TofuDir(root, cluster)
	var refs []tofu.Reference
	for _, pattern := range []string{"*.tf", "*.tfvars"} {
		matches, err := filepath.Glob(filepath.Join(dir, pattern))
		if err != nil {
			return nil, err
		}
		for _, f := range matches {
			if base := filepath.Base(f); base == "dns.tf" || base == "dns-removed.tf" {
				continue
			}
			rel, err := filepath.Rel(root, f)
			if err != nil {
				return nil, err
			}
			src, err := os.ReadFile(f)
			if err != nil {
				return nil, err
			}
			found, err := declared.References(src, filepath.ToSlash(rel))
			if err != nil {
				return nil, err
			}
			refs = append(refs, found...)
		}
	}
	return refs, nil
}
