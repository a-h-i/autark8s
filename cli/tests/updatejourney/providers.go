// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// providers.go puts a project's OpenTofu roots on providers that the version in progress does not use.

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// earlier is a provider version no release uses.
const earlier = "0.0.1"

const platformProvider = `(?:siderolabs/talos|dmacvicar/libvirt|carlpett/sops)"`

var (
	requiredVersion = regexp.MustCompile(`(source\s*=\s*"` + platformProvider + `(?:\s|#[^\n]*\n)*version\s*=\s*)"[^"]*"`)
	lockedEntry     = regexp.MustCompile(`(?ms)^(provider "registry\.opentofu\.org/` + platformProvider + ` \{\n).*?^\}$`)
)

// onEarlierProviders sets the platform's three providers to the version earlier, in versions.tf and the lock file of every root.
func onEarlierProviders(root string) error {
	roots, err := filepath.Glob(filepath.Join(root, "tofu/clusters/*/versions.tf"))
	if err != nil {
		return err
	}
	if len(roots) == 0 {
		return fmt.Errorf("%s has no OpenTofu root", root)
	}
	entry := "${1}  version     = \"" + earlier + "\"\n  constraints = \"" + earlier + "\"\n  hashes = [\n    \"h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\",\n  ]\n}"
	for _, versions := range roots {
		for _, f := range []struct {
			path    string
			pattern *regexp.Regexp
			with    string
		}{
			{versions, requiredVersion, `${1}"` + earlier + `"`},
			{filepath.Join(filepath.Dir(versions), ".terraform.lock.hcl"), lockedEntry, entry},
		} {
			raw, err := os.ReadFile(f.path)
			if err != nil {
				return err
			}
			if found := len(f.pattern.FindAll(raw, -1)); found != 3 {
				return fmt.Errorf("%s names %d of the platform's 3 providers", f.path, found)
			}
			if err := os.WriteFile(f.path, f.pattern.ReplaceAll(raw, []byte(f.with)), 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}
