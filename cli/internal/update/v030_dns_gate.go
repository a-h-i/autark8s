// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// v030_dns_gate.go holds the pre-pin check that keeps clusters still using v0.1 DNS from crossing into v0.3.0.

package update

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

// checkLegacyDNS returns a stop message when any cluster still lists v0.1 DNS entries or keeps an unmigrated dns.tf.
func checkLegacyDNS(root string) (string, error) {
	clusters, err := allProjectClusters(root)
	if err != nil || len(clusters) == 0 {
		return "", err
	}
	settings, err := project.ReadSettings(root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	hasInfraProvider := settings.DNS.Infra.Provider != ""
	handSet, err := entail.HandSetDNSVars(root)
	if err != nil {
		return "", err
	}
	hasLegacyVars := len(handSet) > 0

	var affected []string
	for _, cluster := range clusters {
		hasEntry, err := entail.HasLegacyDNSEntry(root, cluster)
		if err != nil {
			return "", err
		}
		_, statErr := os.Stat(filepath.Join(root, "tofu", "clusters", cluster, "dns.tf"))
		if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
			return "", statErr
		}
		hasDNSTF := statErr == nil
		if hasEntry || (hasDNSTF && (hasInfraProvider || hasLegacyVars)) {
			affected = append(affected, cluster)
		}
	}
	if len(affected) == 0 {
		return "", nil
	}
	return fmt.Sprintf(
		"cannot update to v0.3.0 yet because these clusters still use v0.1 DNS entries or an unmigrated dns.tf: %s\n"+
			"move them on the last v0.2 release following %s\n"+
			"if a project intentionally keeps its own dns.tf without dns.infra.provider in %s, move DNS_DOMAIN and ACME_EMAIL from %s into %s",
		strings.Join(affected, ", "),
		entail.LegacyDNSRunbook,
		project.File,
		entail.DNSVars,
		project.File,
	), nil
}

// allProjectClusters returns the sorted union of clusters named under topology/clusters, kubernetes, and tofu/clusters.
func allProjectClusters(root string) ([]string, error) {
	seen := map[string]bool{}
	entries, err := os.ReadDir(filepath.Join(root, "topology", "clusters"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".yaml") {
			seen[strings.TrimSuffix(e.Name(), ".yaml")] = true
		}
	}
	for _, dir := range []string{filepath.Join(root, "kubernetes"), filepath.Join(root, "tofu", "clusters")} {
		entries, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			if filepath.Base(dir) == "kubernetes" && (e.Name() == "settings" || e.Name() == "autark8s") {
				continue
			}
			seen[e.Name()] = true
		}
	}
	out := make([]string, 0, len(seen))
	for c := range seen {
		out = append(out, c)
	}
	slices.Sort(out)
	return out, nil
}
