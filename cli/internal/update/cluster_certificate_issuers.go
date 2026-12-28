// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// cluster_certificate_issuers.go holds the v0.3.0 step that populates per-cluster certificates.issuers and retires configs/selfsigned-issuer.

package update

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

const (
	// clusterIssuersComment matches cli/internal/project/cluster.yaml.tmpl above certificates:.
	clusterIssuersComment = "# Certificate issuers this cluster runs: names from certificates.issuers in autark8s.yaml, and/or selfsigned.\n"
	selfSignedEntry       = "../../autark8s/configs/selfsigned-issuer"
	legacyLEEntry         = "../../autark8s/configs/letsencrypt-dns01"
	generatedComment      = "What the topology entails, written by `autark8s cluster sync`."
)

// ClusterCertificateIssuers seeds certificates.issuers in each cluster's topology file and migrates
// ../../autark8s/configs/selfsigned-issuer into configs/generated/ without running DNS drivers.
type ClusterCertificateIssuers struct{}

// Apply updates topology/clusters/<cluster>.yaml and retires configs/selfsigned-issuer for every cluster entry.
func (ClusterCertificateIssuers) Apply(env Env) ([]string, error) {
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
		files, err := migrateClusterCertificateIssuers(env.Root, e.Cluster, certs)
		changed = append(changed, files...)
		if err != nil {
			return changed, err
		}
	}
	return changed, nil
}

func migrateClusterCertificateIssuers(root, cluster string, certs project.Certificates) ([]string, error) {
	topoRel := filepath.ToSlash(topology.ClusterFile("", cluster))
	topoPath := filepath.Join(root, topoRel)
	topoRaw, err := os.ReadFile(topoPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	kdir := filepath.ToSlash(topology.KubernetesDir("", cluster))
	configsRel := path.Join(kdir, "configs", "kustomization.yaml")
	configsPath := filepath.Join(root, configsRel)
	resources, err := kustomization.Values(configsPath, "resources")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var selfSignedValues []string
	var hasLegacyLE bool
	for _, v := range resources {
		switch path.Clean(v) {
		case selfSignedEntry:
			selfSignedValues = append(selfSignedValues, v)
		case legacyLEEntry:
			hasLegacyLE = true
		}
	}
	hasSelfSigned := len(selfSignedValues) > 0
	writers, err := fs.Glob(os.DirFS(root), path.Join(kdir, "controllers", "dns-*.sops.yaml"))
	if err != nil {
		return nil, err
	}
	hasWriter := len(writers) > 0

	var changed []string
	topoChanged, err := stateCertificateIssuers(topoPath, topoRaw, certs, hasSelfSigned, hasLegacyLE, hasWriter)
	if err != nil {
		return nil, err
	}
	if topoChanged {
		changed = append(changed, topoRel)
	}

	if !hasSelfSigned {
		return changed, nil
	}

	genDir := path.Join(kdir, "configs", entail.Folder)
	issuersRel := path.Join(genDir, "clusterissuers.yaml")
	issuersPath := filepath.Join(root, issuersRel)
	solvers, err := readExistingSolvers(issuersPath, issuersRel, configsRel, cluster)
	if err != nil {
		return changed, err
	}
	removeEntries := make([]kustomization.Entry, 0, len(selfSignedValues))
	for _, v := range selfSignedValues {
		removeEntries = append(removeEntries, kustomization.Entry{List: "resources", Value: v})
	}
	if err := kustomization.Remove(configsPath, removeEntries...); err != nil {
		return changed, err
	}
	if _, err := kustomization.Add(configsPath, []kustomization.Entry{{List: "resources", Value: entail.Folder, Comment: generatedComment}}); err != nil {
		return changed, err
	}
	changed = append(changed, configsRel)

	activeCerts := project.Certificates{}
	if len(solvers) > 0 {
		activeCerts = certs
	}
	issuersBytes, err := entail.RenderClusterIssuers(activeCerts, solvers, true)
	if err != nil {
		return changed, err
	}
	kustRel := path.Join(genDir, "kustomization.yaml")
	kustBytes, err := entail.RenderConfigsKustomization(true, len(solvers) > 0)
	if err != nil {
		return changed, err
	}
	if err := os.MkdirAll(filepath.Join(root, genDir), 0o755); err != nil {
		return changed, err
	}
	if err := os.WriteFile(issuersPath, issuersBytes, 0o644); err != nil {
		return changed, err
	}
	changed = append(changed, issuersRel)
	if err := os.WriteFile(filepath.Join(root, kustRel), kustBytes, 0o644); err != nil {
		return changed, err
	}
	return append(changed, kustRel), nil
}

func stateCertificateIssuers(file string, raw []byte, certs project.Certificates, hasSelfSigned, hasLegacyLE, hasWriter bool) (bool, error) {
	docs, err := yamledit.Decode(raw)
	if err != nil {
		return false, fmt.Errorf("%s: %w", file, err)
	}
	if len(docs) > 0 && len(docs[0].Content) > 0 && yamledit.Key(docs[0].Content[0], "certificates") != nil {
		return false, nil
	}
	selected := map[string]bool{}
	if !(hasSelfSigned && !hasWriter) {
		for _, name := range certs.Names() {
			selected[name] = true
		}
	}
	if hasLegacyLE {
		selected[project.LetsEncryptDNS01] = true
	}
	if hasSelfSigned {
		selected[project.ReservedIssuer] = true
	}
	if len(selected) == 0 {
		return false, nil
	}
	issuers := make([]string, 0, len(selected))
	for name := range selected {
		issuers = append(issuers, name)
	}
	slices.Sort(issuers)
	out := strings.TrimRight(string(raw), "\n") + "\n" + clusterIssuersComment + "certificates:\n  issuers: [" + strings.Join(issuers, ", ") + "]\n"
	check, err := yamledit.Decode([]byte(out))
	if err != nil || len(check) != 1 || len(check[0].Content) == 0 || yamledit.Get(check[0].Content[0], "certificates") == nil {
		return false, fmt.Errorf("can't add certificates.issuers to %s: it is not one block mapping", file)
	}
	if err := os.WriteFile(file, []byte(out), 0o644); err != nil {
		return false, err
	}
	return true, nil
}

func readExistingSolvers(file, rel, configsRel, cluster string) ([]entail.DNS01Solver, error) {
	raw, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(string(raw), clusterSyncHeader) {
		return nil, fmt.Errorf("%s is not as autark8s wrote it: restore it from git, or remove %s from %s first and then run `autark8s cluster sync %s --files-only`", rel, selfSignedEntry, configsRel, cluster)
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	for {
		var doc struct {
			Kind string `yaml:"kind"`
			Spec struct {
				ACME *struct {
					Solvers []entail.DNS01Solver `yaml:"solvers"`
				} `yaml:"acme"`
			} `yaml:"spec"`
		}
		if err := dec.Decode(&doc); errors.Is(err, io.EOF) {
			return nil, nil
		} else if err != nil {
			return nil, fmt.Errorf("%s: %w", rel, err)
		}
		if doc.Kind == "ClusterIssuer" && doc.Spec.ACME != nil && len(doc.Spec.ACME.Solvers) > 0 {
			return doc.Spec.ACME.Solvers, nil
		}
	}
}
