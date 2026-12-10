// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// pins_hcl.go finds the pins in each cluster's tofu/clusters/<cluster>/main.tf: the source of the
// platform's modules.

package update

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// scanTofu reads each cluster's modules: the source of the platform's cluster and cluster-host.
func (s *pinSet) scanTofu() error {
	files, err := filepath.Glob(filepath.Join(s.root, "tofu", "clusters", "*", "main.tf"))
	if err != nil {
		return err
	}
	for _, f := range files {
		rel := "tofu/clusters/" + filepath.Base(filepath.Dir(f)) + "/main.tf"
		doc, err := s.read(rel)
		if err != nil {
			return err
		}
		file, diags := hclsyntax.ParseConfig(doc, rel, hcl.InitialPos)
		if diags.HasErrors() {
			return fmt.Errorf("%s: %s", rel, diags.Error())
		}
		body, _ := file.Body.(*hclsyntax.Body)
		for _, block := range body.Blocks {
			if block.Type != "module" || len(block.Labels) != 1 {
				continue
			}
			attr, ok := block.Body.Attributes["source"]
			if !ok {
				continue
			}
			value, diags := attr.Expr.Value(nil)
			if diags.HasErrors() || !value.Type().Equals(cty.String) {
				continue
			}
			if err := s.addModule(rel, "module."+block.Labels[0]+" source", value.AsString(), attr.Expr.Range()); err != nil {
				return err
			}
		}
	}
	return nil
}

// addModule adds the pin of a module's source when it is one of the platform's modules.
func (s *pinSet) addModule(rel, name, source string, r hcl.Range) error {
	address, _, _ := strings.Cut(source, "?")
	module := path.Base(address)
	if i := strings.LastIndex(address, "//"); strings.Contains(source, "://") && i > strings.Index(address, "://")+2 {
		module = address[i+2:]
	}
	if module != "cluster" && module != "cluster-host" {
		return nil
	}
	if !strings.Contains(source, "://") {
		s.add(pin{file: rel, name: name + " " + source, folder: true})
		return nil
	}
	tag := queryValue(source, "tag")
	if tag == "" {
		return fmt.Errorf("%s: %s %q has no ?tag=", rel, name, source)
	}
	// The range includes the quotes.
	s.add(pin{file: rel, name: name, release: tag, start: r.Start.Byte + 1, end: r.End.Byte - 1,
		render: func(release string, _ Digests) (string, error) { return setQuery(source, "tag", release) }})
	return nil
}
