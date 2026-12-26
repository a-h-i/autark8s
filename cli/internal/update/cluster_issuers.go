// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// cluster_issuers.go holds the v0.2.4 step that replaces configs/generated/clusterissuer-patch.yaml with clusterissuers.yaml.

package update

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// ClusterIssuers migrates each cluster's configs/generated/clusterissuer-patch.yaml into clusterissuers.yaml and
// updates configs/generated/kustomization.yaml without running any DNS driver binary.
type ClusterIssuers struct{}

// Apply replaces legacy clusterissuer-patch.yaml files using their resolved solvers and autark8s.yaml's certificates.issuers.
func (ClusterIssuers) Apply(env Env) ([]string, error) {
	entries, err := topology.EntryFiles(env.Root)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, nil
	}
	certs, err := project.ReadCertificates(env.Root)
	if err != nil {
		return nil, err
	}
	var changed []string
	for _, e := range entries {
		files, err := migrateClusterIssuers(env.Root, e.Cluster, certs)
		changed = append(changed, files...)
		if err != nil {
			return changed, err
		}
	}
	return changed, nil
}

func migrateClusterIssuers(root, cluster string, certs project.Certificates) ([]string, error) {
	genDir := path.Join(filepath.ToSlash(topology.KubernetesDir("", cluster)), "configs", entail.Folder)
	patchRel := path.Join(genDir, entail.LegacyIssuerPatchFile)
	patchPath := filepath.Join(root, patchRel)
	raw, err := os.ReadFile(patchPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(string(raw), clusterSyncHeader) {
		return nil, fmt.Errorf("%s is not as autark8s wrote it: restore it or run `autark8s cluster sync %s --files-only`", patchRel, cluster)
	}
	hasSolvers := len(certs.Issuers) > 0
	var solvers []entail.DNS01Solver
	if hasSolvers {
		solvers, err = parseLegacySolvers(raw, patchRel, cluster)
		if err != nil {
			return nil, err
		}
	}

	kustomizationRel := path.Join(genDir, "kustomization.yaml")
	kustomizationBytes, err := entail.RenderConfigsKustomization(hasSolvers)
	if err != nil {
		return nil, err
	}
	var changed []string
	if hasSolvers {
		issuersRel := path.Join(genDir, "clusterissuers.yaml")
		issuersBytes, err := entail.RenderClusterIssuers(certs, solvers)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(root, issuersRel), issuersBytes, 0o644); err != nil {
			return nil, err
		}
		changed = append(changed, issuersRel)
	}
	if err := os.WriteFile(filepath.Join(root, kustomizationRel), kustomizationBytes, 0o644); err != nil {
		return changed, err
	}
	changed = append(changed, kustomizationRel)
	if err := os.Remove(patchPath); err != nil {
		return changed, err
	}
	return append(changed, patchRel), nil
}

func parseLegacySolvers(raw []byte, patchRel, cluster string) ([]entail.DNS01Solver, error) {
	var ops []struct {
		Op    string             `yaml:"op"`
		Path  string             `yaml:"path"`
		Value entail.DNS01Solver `yaml:"value"`
	}
	if err := yaml.Unmarshal(raw, &ops); err != nil {
		return nil, fmt.Errorf("%s: %w", patchRel, err)
	}
	if len(ops) == 0 {
		return nil, fmt.Errorf("%s holds no DNS-01 solvers: run `autark8s cluster sync %s --files-only`", patchRel, cluster)
	}
	solvers := make([]entail.DNS01Solver, 0, len(ops))
	for _, op := range ops {
		if op.Op != "add" || op.Path != "/spec/acme/solvers/-" {
			return nil, fmt.Errorf("%s has an unexpected patch (%s %s): run `autark8s cluster sync %s --files-only`", patchRel, op.Op, op.Path, cluster)
		}
		solvers = append(solvers, op.Value)
	}
	return solvers, nil
}
