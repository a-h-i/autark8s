// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// cluster_certificate_issuers.go holds the v0.3.0 step that populates per-cluster certificates.issuers and retires configs/selfsigned-issuer.

package update

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/textfile"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

const (
	// clusterIssuersComment matches cli/internal/project/cluster.yaml.tmpl above certificates:.
	clusterIssuersComment = "# Certificate issuers this cluster runs: names from certificates.issuers in autark8s.yaml, and/or selfsigned.\n"
	selfSignedEntry       = "../../autark8s/configs/selfsigned-issuer"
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
	topoRaw, err := textfile.Read(topoPath)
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
	for _, v := range resources {
		if path.Clean(v) == selfSignedEntry {
			selfSignedValues = append(selfSignedValues, v)
		}
	}
	hasSelfSigned := len(selfSignedValues) > 0
	writers, err := fs.Glob(os.DirFS(root), path.Join(kdir, "controllers", "dns-*.sops.yaml"))
	if err != nil {
		return nil, err
	}
	hasWriter := len(writers) > 0

	var changed []string
	handwritten, err := hasLegacyIssuer(filepath.Join(root, kdir))
	if err != nil {
		return nil, err
	}
	topoChanged, err := stateCertificateIssuers(topoPath, topoRaw, certs, hasSelfSigned, hasWriter, handwritten)
	if err != nil {
		return nil, err
	}
	if topoChanged {
		changed = append(changed, topoRel)
	}

	varsRel := path.Join(kdir, "cluster-vars.yaml")
	varsChanged, err := updateClusterIssuer(filepath.Join(root, varsRel), topoPath)
	if err != nil {
		return changed, err
	}
	if varsChanged {
		changed = append(changed, varsRel)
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
	issuersBytes, err := entail.RenderClusterIssuers(certs, solvers, true)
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
	changed = append(changed, issuersRel)
	if err := os.WriteFile(issuersPath, issuersBytes, 0o644); err != nil {
		return changed, err
	}
	changed = append(changed, kustRel)
	if err := os.WriteFile(filepath.Join(root, kustRel), kustBytes, 0o644); err != nil {
		return changed, err
	}
	// The retired entry goes last: a run after a failed one finds its work by it.
	changed = append(changed, configsRel)
	if _, err := kustomization.Add(configsPath, []kustomization.Entry{{List: "resources", Value: entail.Folder, Comment: generatedComment}}); err != nil {
		return changed, err
	}
	removeEntries := make([]kustomization.Entry, 0, len(selfSignedValues))
	for _, v := range selfSignedValues {
		removeEntries = append(removeEntries, kustomization.Entry{List: "resources", Value: v})
	}
	return changed, kustomization.Remove(configsPath, removeEntries...)
}

func hasLegacyIssuer(dir string) (bool, error) {
	found := false
	err := filepath.WalkDir(dir, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == entail.Folder {
			return filepath.SkipDir
		}
		if !d.Type().IsRegular() || (filepath.Ext(file) != ".yaml" && filepath.Ext(file) != ".yml") {
			return nil
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if !bytes.Contains(raw, []byte(project.LetsEncryptDNS01)) {
			return nil
		}
		docs, err := yamledit.Decode(raw)
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		for _, doc := range docs {
			if len(doc.Content) == 0 {
				continue
			}
			obj := doc.Content[0]
			if yamledit.Scalar(obj, "kind") == "ClusterIssuer" && yamledit.Scalar(yamledit.Get(obj, "metadata"), "name") == project.LetsEncryptDNS01 {
				found = true
				return filepath.SkipAll
			}
		}
		return nil
	})
	return found, err
}

func updateClusterIssuer(file, topo string) (bool, error) {
	raw, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !bytes.HasPrefix(raw, []byte(clusterSyncHeader)) {
		return false, nil
	}
	data, err := os.ReadFile(topo)
	if err != nil {
		return false, err
	}
	c, err := topology.ParseCluster(topo, data)
	if err != nil {
		return false, err
	}
	issuer, err := c.ClusterIssuer()
	if err != nil {
		return false, err
	}
	docs, err := yamledit.Decode(raw)
	if err != nil || len(docs) != 1 || len(docs[0].Content) == 0 {
		return false, fmt.Errorf("%s: expected one generated ConfigMap", file)
	}
	values := yamledit.Get(docs[0].Content[0], "data")
	if values == nil || values.Kind != yaml.MappingNode {
		return false, fmt.Errorf("%s: expected ConfigMap data", file)
	}
	if yamledit.Scalar(values, "CLUSTER_ISSUER") == issuer {
		return false, nil
	}
	for i := 0; i < len(values.Content); i += 2 {
		if values.Content[i].Value == "CLUSTER_ISSUER" {
			values.Content = slices.Delete(values.Content, i, i+2)
			break
		}
	}
	if issuer != "" {
		values.Content = append(values.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "CLUSTER_ISSUER"}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: issuer})
	}
	out, err := yamledit.Encode(docs)
	if err != nil {
		return false, err
	}
	return true, os.WriteFile(file, out, 0o644)
}

func stateCertificateIssuers(file string, raw []byte, certs project.Certificates, hasSelfSigned, hasWriter, handwritten bool) (bool, error) {
	c, err := topology.ParseCluster(file, raw)
	if err != nil {
		return false, err
	}
	if c.StatesCertificates() {
		names, err := c.CertificateIssuers()
		if err != nil {
			return false, err
		}
		if !needsLegacyDefault(names, handwritten) {
			return false, nil
		}
		docs, err := yamledit.Decode(raw)
		if err != nil {
			return false, err
		}
		block := yamledit.Deref(yamledit.Get(docs[0].Content[0], "certificates"))
		if yamledit.Key(block, "default_issuer") != nil {
			return false, nil
		}
		block.Content = append(block.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "default_issuer"}, &yaml.Node{Kind: yaml.ScalarNode, Value: project.LetsEncryptDNS01})
		out, err := yamledit.Encode(docs)
		if err != nil {
			return false, err
		}
		return true, os.WriteFile(file, out, 0o644)
	}
	selected := map[string]bool{}
	if !(hasSelfSigned && !hasWriter) {
		for _, name := range certs.Names() {
			selected[name] = true
		}
	}
	if hasSelfSigned {
		selected[project.ReservedIssuer] = true
	}
	if len(selected) == 0 && !handwritten {
		return false, nil
	}
	issuers := make([]string, 0, len(selected))
	for name := range selected {
		issuers = append(issuers, name)
	}
	slices.Sort(issuers)
	out := strings.TrimRight(string(raw), "\n") + "\n" + clusterIssuersComment + "certificates:\n  issuers: [" + strings.Join(issuers, ", ") + "]\n"
	if needsLegacyDefault(issuers, handwritten) {
		out += "  default_issuer: " + project.LetsEncryptDNS01 + "\n"
	}
	check, err := yamledit.Decode([]byte(out))
	if err != nil || len(check) != 1 || len(check[0].Content) == 0 || yamledit.Get(check[0].Content[0], "certificates") == nil {
		return false, fmt.Errorf("can't add certificates.issuers to %s: it is not one block mapping", file)
	}
	if err := os.WriteFile(file, []byte(out), 0o644); err != nil {
		return false, err
	}
	return true, nil
}

func needsLegacyDefault(names []string, handwritten bool) bool {
	if slices.Contains(names, project.LetsEncryptDNS01) {
		return len(names) > 1
	}
	return handwritten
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
	parsed, err := yamledit.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", rel, err)
	}
	for _, d := range parsed.Docs() {
		var doc struct {
			Kind string `yaml:"kind"`
			Spec struct {
				ACME *struct {
					Solvers []entail.DNS01Solver `yaml:"solvers"`
				} `yaml:"acme"`
			} `yaml:"spec"`
		}
		if err := d.Decode(&doc); err != nil {
			return nil, fmt.Errorf("%s: %w", rel, err)
		}
		if doc.Kind == "ClusterIssuer" && doc.Spec.ACME != nil && len(doc.Spec.ACME.Solvers) > 0 {
			return doc.Spec.ACME.Solvers, nil
		}
	}
	return nil, nil
}
