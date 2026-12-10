// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"text/template"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

//go:embed kubernetes/*.tmpl kubernetes/cilium/*.tmpl
var kubernetesStarter embed.FS

var kubernetesTemplates = template.Must(template.ParseFS(kubernetesStarter, "kubernetes/*.tmpl"))
var ciliumTemplates = template.Must(template.ParseFS(kubernetesStarter, "kubernetes/cilium/*.tmpl"))

var (
	artifactPattern = regexp.MustCompile(`^oci://[a-z0-9.:-]+(/[a-z0-9._-]+)+$`)
	tagPattern      = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)
	digestPattern   = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	ghcrPattern     = regexp.MustCompile(`^oci://ghcr\.io/([a-z0-9._-]+)/([a-z0-9._-]+)/kubernetes$`)
)

// Signer holds Go regexps over the issuer and subject of the artifact's keyless cosign certificate.
type Signer struct {
	Issuer  string
	Subject string
}

// Signer is the release workflow of <owner>/<repo> for oci://ghcr.io/<owner>/<repo>/kubernetes, else nil.
func (k KubernetesFolder) Signer() *Signer {
	m := ghcrPattern.FindStringSubmatch(k.Artifact)
	if m == nil {
		return nil
	}
	return &Signer{
		Issuer: `^https://token\.actions\.githubusercontent\.com$`,
		Subject: `^https://github\.com/` + regexp.QuoteMeta(m[1]) + `/` + regexp.QuoteMeta(m[2]) +
			`/\.github/workflows/release\.yaml@refs/tags/v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$`,
	}
}

// KubernetesFolder is what a cluster's folder under kubernetes/ is written from.
type KubernetesFolder struct {
	Cluster string
	// ID is the cluster's ID, read from the topology.
	ID int
	// Artifact is the oci:// address of the platform's Kubernetes artifact; Tag and Digest name the release.
	Artifact string
	Tag      string
	Digest   string
	// Insecure lets Flux read the artifact from a registry without TLS.
	Insecure bool
}

func (k KubernetesFolder) validate() error {
	switch {
	case !namePattern.MatchString(k.Cluster):
		return fmt.Errorf("name %q: lower-case letters, digits and dashes, starting with a letter", k.Cluster)
	case !artifactPattern.MatchString(k.Artifact):
		return fmt.Errorf("artifact %q is not an oci:// address", k.Artifact)
	case !tagPattern.MatchString(k.Tag):
		return fmt.Errorf("tag %q is not an artifact's tag", k.Tag)
	case k.Digest != "" && !digestPattern.MatchString(k.Digest):
		return fmt.Errorf("digest %q is not a sha256 digest", k.Digest)
	}
	return nil
}

// files maps each file of the folder, in the order written, to its template set and template.
func (k KubernetesFolder) files() []struct {
	path string
	set  *template.Template
	name string
} {
	type f = struct {
		path string
		set  *template.Template
		name string
	}
	return []f{
		{"kustomization.yaml", kubernetesTemplates, "kustomization.yaml.tmpl"},
		{k.Cluster + ".autark8s.yaml", kubernetesTemplates, "autark8s.yaml.tmpl"},
		{"controllers/kustomization.yaml", kubernetesTemplates, "controllers.yaml.tmpl"},
		{"controllers/cilium/values.yaml", ciliumTemplates, "values.yaml.tmpl"},
		{"configs/kustomization.yaml", kubernetesTemplates, "configs.yaml.tmpl"},
		{"configs/platform-monitoring/kustomization.yaml", kubernetesTemplates, "platform-monitoring.yaml.tmpl"},
		{"apps/kustomization.yaml", kubernetesTemplates, "apps.yaml.tmpl"},
	}
}

// AddClusterKubernetes writes the cluster's folder under kubernetes/ into the project at root: its
// Flux entry, the platform's release, and the three layers with the parts every cluster runs. The
// cluster must be in the topology, and no file of the folder may exist.
func AddClusterKubernetes(root string, k KubernetesFolder) ([]string, error) {
	if err := k.validate(); err != nil {
		return nil, err
	}
	file := filepath.Join(root, "topology", "clusters", k.Cluster+".yaml")
	raw, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("the project has no cluster %s (%s)", k.Cluster, file)
	} else if err != nil {
		return nil, err
	}
	var cluster struct {
		ID int `yaml:"id"`
	}
	if err := yaml.Unmarshal(raw, &cluster); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	k.ID = cluster.ID
	dir := filepath.Join(root, "kubernetes", k.Cluster)
	contents := map[string][]byte{}
	for _, f := range k.files() {
		if _, err := os.Stat(filepath.Join(dir, f.path)); err == nil {
			return nil, fmt.Errorf("%s: %w", filepath.Join(dir, f.path), ErrExists)
		}
		var out bytes.Buffer
		if err := f.set.ExecuteTemplate(&out, f.name, k); err != nil {
			return nil, err
		}
		contents[f.path] = out.Bytes()
	}
	var paths []string
	for _, f := range k.files() {
		path := filepath.Join(dir, filepath.FromSlash(f.path))
		if err := writeNew(path, contents[f.path]); err != nil {
			return paths, err
		}
		paths = append(paths, path)
	}
	// A cluster whose nodes have data disks runs TopoLVM from the start.
	if has, err := topology.HasDataDisks(root, k.Cluster); err != nil {
		return paths, err
	} else if has {
		if _, err := AddComponent(root, k.Cluster, "infra:topolvm"); err != nil {
			return paths, err
		}
	}
	return paths, nil
}
