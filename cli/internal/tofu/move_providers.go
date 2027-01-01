// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"github.com/a-h-i/autark8s/cli/internal/textfile"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

const (
	versionsFile = "versions.tf"
	registry     = "registry.opentofu.org/"
)

// ProviderMove is what makes a cluster root name the provider versions of a lock file.
type ProviderMove struct {
	// Files are the files to write, versions.tf before the lock file.
	Files []MovedFile
	// Left says why the root is left as it is although it names other versions; Files is then empty.
	Left string
	// Behind names the providers the move is about, each with the version it needs.
	Behind []string
	// Unlocked names the providers the root's lock file lacks, each with its version: `tofu init` adds them.
	Unlocked []string
}

// MovedFile is a file of the root, by its path relative to the project's root, and its new text.
type MovedFile struct{ Rel, Text string }

// lockedProvider is a provider's entry in a lock file.
type lockedProvider struct {
	source, version string
	// start and end are where the entry is in the file.
	start, end int
}

func (p lockedProvider) String() string { return p.source + " " + p.version }

// requiredProvider is a provider with a version in a required_providers block.
type requiredProvider struct {
	source, version string
	// start and end are where the version is in the file, its quotes included; plain says it is written there as it reads.
	start, end int
	plain      bool
}

// rootFile is a configuration file of a root; body is nil when it is JSON or does not parse.
type rootFile struct {
	name string
	body *hclsyntax.Body
	// requires says whether the text has a required_providers.
	requires bool
}

// MoveProviders finds what the root of cluster needs to name the versions of the lock file wanted, for the providers that file
// has. It changes no other provider, and no lock entry that is at its version already.
func MoveProviders(projectRoot, cluster string, wanted []byte) (ProviderMove, error) {
	rel := filepath.ToSlash(topology.TofuDir("", cluster))
	dir := filepath.Join(projectRoot, filepath.FromSlash(rel))
	want, ok := lockedProviders(string(wanted))
	if !ok {
		return ProviderMove{}, errors.New("the wanted lock file does not parse")
	}
	versions, err := readOptional(filepath.Join(dir, versionsFile))
	if err != nil {
		return ProviderMove{}, err
	}
	lock, err := readOptional(filepath.Join(dir, providerLock))
	if err != nil {
		return ProviderMove{}, err
	}
	others, err := otherFiles(dir)
	if err != nil {
		return ProviderMove{}, err
	}
	shared, err := sharesFiles(projectRoot, rel)
	if err != nil {
		return ProviderMove{}, err
	}
	body, ok := parseHCL(string(versions))
	if !ok {
		return ProviderMove{Left: versionsFile + " does not parse", Behind: names(want)}, nil
	}
	locked, ok := lockedProviders(string(lock))
	if !ok {
		return ProviderMove{Left: providerLock + " does not parse", Behind: names(want)}, nil
	}

	movedVersions, behind, plain := moveRequired(string(versions), requiredIn(string(versions), body), want)
	movedLock, lockBehind, unlocked := moveLocked(string(lock), locked, string(wanted), want)
	elsewhere := statedElsewhere(others, want)
	behind = slices.Concat(behind, lockBehind, elsewhere.behind)
	if lock == nil && onlyThese(append(others, rootFile{name: versionsFile, body: body}), want) {
		movedLock, unlocked = string(wanted), nil
	}
	move := ProviderMove{Unlocked: names(unlocked)}
	if movedVersions != string(versions) {
		move.Files = append(move.Files, MovedFile{rel + "/" + versionsFile, movedVersions})
	}
	if movedLock != string(lock) {
		move.Files = append(move.Files, MovedFile{rel + "/" + providerLock, movedLock})
	}
	if len(behind) == 0 && len(move.Files) == 0 {
		return move, nil
	}
	left := ""
	switch {
	case shared:
		left = versionsFile + " or " + providerLock + " is a link, or another root's too"
	case elsewhere.unreadable != "":
		left = elsewhere.unreadable + " may state them too, and is JSON or does not parse"
	case elsewhere.file != "":
		left = elsewhere.file + " states them, not " + versionsFile
	case !plain:
		left = "a version in " + versionsFile + " is not written as a plain value"
	}
	for _, w := range want {
		if len(behind) == 0 || slices.Contains(behind, w) {
			move.Behind = append(move.Behind, w.String())
		}
	}
	if left == "" {
		return move, nil
	}
	return ProviderMove{Left: left, Behind: move.Behind}, nil
}

// comparableSource is a provider's source as OpenTofu compares it: in lower case, and without the default registry.
func comparableSource(source string) string {
	return strings.TrimPrefix(strings.ToLower(source), registry)
}

// readOptional is textfile.Read, and nil for a file that is not there.
func readOptional(file string) ([]byte, error) {
	raw, err := textfile.Read(file)
	if os.IsNotExist(err) {
		return nil, nil
	}
	return raw, err
}

func names(providers []lockedProvider) []string {
	var out []string
	for _, p := range providers {
		out = append(out, p.String())
	}
	return out
}

// lockedProviders returns the entries of a lock file, and false when it does not parse.
func lockedProviders(lock string) ([]lockedProvider, bool) {
	body, ok := parseHCL(lock)
	if !ok {
		return nil, false
	}
	var out []lockedProvider
	for _, block := range body.Blocks {
		version, ok := block.Body.Attributes["version"]
		if block.Type != "provider" || len(block.Labels) != 1 || !ok {
			continue
		}
		text, _ := constantString(version.Expr)
		at := block.Range()
		out = append(out, lockedProvider{comparableSource(block.Labels[0]), text, at.Start.Byte, at.End.Byte})
	}
	return out, true
}

// moveLocked returns the lock file with the wanted entry in place of each one at another version, the providers it moved, and those it has no entry of.
func moveLocked(lock string, locked []lockedProvider, wanted string, want []lockedProvider) (moved string, behind, unlocked []lockedProvider) {
	find := func(source string) func(lockedProvider) bool {
		return func(p lockedProvider) bool { return p.source == source }
	}
	moved = lock
	for _, entry := range slices.Backward(locked) {
		i := slices.IndexFunc(want, find(entry.source))
		if i < 0 || want[i].version == entry.version {
			continue
		}
		moved = moved[:entry.start] + wanted[want[i].start:want[i].end] + moved[entry.end:]
		behind = append(behind, want[i])
	}
	for _, w := range want {
		if !slices.ContainsFunc(locked, find(w.source)) {
			unlocked = append(unlocked, w)
		}
	}
	return moved, behind, unlocked
}

// requiredIn returns the providers with a source and a version in the required_providers blocks of body, which is text parsed, in the order of the file.
func requiredIn(text string, body *hclsyntax.Body) []requiredProvider {
	var out []requiredProvider
	for _, block := range body.Blocks {
		if block.Type != "terraform" {
			continue
		}
		for _, required := range block.Body.Blocks {
			if required.Type != "required_providers" {
				continue
			}
			for _, attribute := range required.Body.Attributes {
				if p, ok := requirement(text, attribute.Expr); ok {
					out = append(out, p)
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b requiredProvider) int { return a.start - b.start })
	return out
}

func requirement(text string, expr hclsyntax.Expression) (requiredProvider, bool) {
	object, ok := expr.(*hclsyntax.ObjectConsExpr)
	if !ok {
		return requiredProvider{}, false
	}
	var p requiredProvider
	versioned := false
	for _, item := range object.Items {
		key, _ := constantString(item.KeyExpr)
		value, constant := constantString(item.ValueExpr)
		switch key {
		case "source":
			p.source = comparableSource(value)
		case "version":
			at := item.ValueExpr.Range()
			versioned = true
			p.version, p.start, p.end = value, at.Start.Byte, at.End.Byte
			p.plain = constant && p.end <= len(text) && text[p.start:p.end] == `"`+value+`"`
		}
	}
	return p, versioned && p.source != ""
}

// moveRequired returns versions.tf with each wanted provider's version in place of another, and the providers it moved; plain is false when one can't be replaced.
func moveRequired(versions string, required []requiredProvider, want []lockedProvider) (moved string, behind []lockedProvider, plain bool) {
	moved, plain = versions, true
	for _, p := range slices.Backward(required) {
		i := behindAt(p, want)
		if i < 0 {
			continue
		}
		behind = append(behind, want[i])
		if !p.plain {
			plain = false
			continue
		}
		moved = moved[:p.start] + `"` + want[i].version + `"` + moved[p.end:]
	}
	return moved, behind, plain
}

// behindAt is the index in want of the provider p when it states another version, or -1.
func behindAt(p requiredProvider, want []lockedProvider) int {
	return slices.IndexFunc(want, func(w lockedProvider) bool { return w.source == p.source && w.version != p.version })
}

// otherFiles returns the root's configuration files other than versions.tf, without the files of variables.
func otherFiles(dir string) ([]rootFile, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []rootFile
	for _, entry := range entries {
		name := entry.Name()
		asHCL, asJSON := configFile(name)
		variables := path.Ext(strings.TrimSuffix(name, ".json")) == ".tfvars"
		if entry.IsDir() || name == versionsFile || variables || !asHCL && !asJSON {
			continue
		}
		raw, err := textfile.Read(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		file := rootFile{name: name, requires: strings.Contains(string(raw), "required_providers")}
		if asHCL {
			file.body, _ = parseHCL(string(raw))
		}
		out = append(out, file)
	}
	return out, nil
}

// elsewhere is what files other than versions.tf say of the wanted providers.
type elsewhere struct {
	// unreadable is the first file that can't be read for it, and file the first that states another version.
	unreadable, file string
	behind           []lockedProvider
}

func statedElsewhere(files []rootFile, want []lockedProvider) elsewhere {
	var out elsewhere
	for _, f := range files {
		if f.body == nil {
			if f.requires && out.unreadable == "" {
				out.unreadable = f.name
			}
			continue
		}
		for _, p := range requiredIn("", f.body) {
			if i := behindAt(p, want); i >= 0 {
				out.behind = append(out.behind, want[i])
				if out.file == "" {
					out.file = f.name
				}
			}
		}
	}
	return out
}

// onlyThese says whether the files need no provider but the wanted ones and OpenTofu's own, and call only the platform's modules.
func onlyThese(files []rootFile, want []lockedProvider) bool {
	known := []string{"terraform"}
	for _, w := range want {
		known = append(known, path.Base(w.source))
	}
	for _, f := range files {
		if f.body == nil {
			return false
		}
		for _, block := range f.body.Blocks {
			switch block.Type {
			case "module":
				if !ofPlatform(block) {
					return false
				}
			case "provider", "resource", "data", "ephemeral":
				if len(block.Labels) == 0 {
					return false
				}
				name, _, _ := strings.Cut(block.Labels[0], "_")
				if !slices.Contains(known, name) {
					return false
				}
			case "terraform":
				if !requiresOnly(block, want) {
					return false
				}
			}
		}
	}
	return true
}

// requiresOnly says whether every provider the terraform block requires is a wanted one.
func requiresOnly(block *hclsyntax.Block, want []lockedProvider) bool {
	for _, required := range block.Body.Blocks {
		if required.Type != "required_providers" {
			continue
		}
		for _, attribute := range required.Body.Attributes {
			p, _ := requirement("", attribute.Expr)
			if !slices.ContainsFunc(want, func(w lockedProvider) bool { return w.source == p.source }) {
				return false
			}
		}
	}
	return true
}

// constantString is the text of an expression that is a string and depends on nothing.
func constantString(expr hcl.Expression) (string, bool) {
	value, diags := expr.Value(nil)
	if diags.HasErrors() || value.Type() != cty.String || !value.IsKnown() || value.IsNull() {
		return "", false
	}
	return value.AsString(), true
}
