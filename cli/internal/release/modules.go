// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package release

import (
	"fmt"
	"path"
	"strings"
)

// ModuleArtifact is where the release workflow publishes and signs the platform's OpenTofu modules.
const ModuleArtifact = "oci://ghcr.io/" + Repository + "/tofu"

// The query keys of a module source on ModuleArtifact: a release by tag, or by the digest verified for it.
const (
	ModuleTagKey    = "tag"
	ModuleDigestKey = "digest"
)

// ModuleByDigest is the module package's source that OpenTofu fetches by a verified digest.
func ModuleByDigest(digest string) string {
	return ModuleArtifact + "?" + ModuleDigestKey + "=" + digest
}

// ModuleTag returns the release a module package's source names by tag, or false for any other source.
func ModuleTag(modules string) (string, bool) {
	address, query, _ := strings.Cut(modules, "?")
	if strings.TrimRight(address, "/") != ModuleArtifact {
		return "", false
	}
	var tag string
	for _, part := range strings.Split(query, "&") {
		if v, ok := strings.CutPrefix(part, ModuleTagKey+"="); ok {
			tag = v
		}
	}
	return tag, tag != ""
}

// ModuleSource is the source of one module of the package modules, `<package>//<module>?query`, with the
// package's own query kept; modules must be an address with a scheme.
func ModuleSource(modules, module string) string {
	address, query, hasQuery := strings.Cut(modules, "?")
	source := strings.TrimRight(address, "/") + "//" + module
	if hasQuery {
		source += "?" + query
	}
	return source
}

// SplitModuleSource returns the package and the module of a module source, without its query; a source with
// no `//` after its scheme, or no scheme, is all package, with the last element of its path as the module.
func SplitModuleSource(source string) (pkg, module string) {
	address, _, _ := strings.Cut(source, "?")
	if i := strings.LastIndex(address, "//"); strings.Contains(source, "://") && i > strings.Index(address, "://")+2 {
		return address[:i], address[i+2:]
	}
	return address, path.Base(address)
}

// QueryValue returns the query key's value in source, or "".
func QueryValue(source, key string) string {
	_, query, _ := strings.Cut(source, "?")
	for _, part := range strings.Split(query, "&") {
		if v, ok := strings.CutPrefix(part, key+"="); ok {
			return v
		}
	}
	return ""
}

// SetQuery returns source with the query key set to value, in its place; source must carry the key.
func SetQuery(source, key, value string) (string, error) {
	return ReplaceQuery(source, key, key, value)
}

// ReplaceQuery returns source with the query key replaced by to=value, in its place, and every other key
// kept; source must carry the key.
func ReplaceQuery(source, key, to, value string) (string, error) {
	base, query, ok := strings.Cut(source, "?")
	if !ok {
		return "", fmt.Errorf("%q has no ?%s=", source, key)
	}
	parts := strings.Split(query, "&")
	for i, part := range parts {
		if strings.HasPrefix(part, key+"=") {
			parts[i] = to + "=" + value
			return base + "?" + strings.Join(parts, "&"), nil
		}
	}
	return "", fmt.Errorf("%q has no ?%s=", source, key)
}
