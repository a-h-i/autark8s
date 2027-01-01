// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// StandInAgeKey has the shape of a cluster's age key, for what is judged before the key is made.
var StandInAgeKey = "age1" + strings.Repeat("q", 58)

var talosContract = regexp.MustCompile(`^v[0-9]+\.[0-9]+`)

// NewCluster is what a new cluster is written from. The cluster's name is Topology.Name.
type NewCluster struct {
	Topology   Cluster
	Tofu       TofuRoot
	Kubernetes KubernetesFolder
}

// ArtifactVerifier gives the digest of a release's artifact once its signature verifies.
type ArtifactVerifier interface {
	Artifact(artifact, version string) (string, error)
}

// CheckNewCluster refuses a cluster that no new one can be or that has any part already.
func (c Cluster) CheckNewCluster(root string, keys Keys) error {
	if err := c.Check(); err != nil {
		return err
	}
	if err := checkNewClusterName(c.Name); err != nil {
		return err
	}
	if _, ok := keys.Clusters[c.Name]; ok {
		return fmt.Errorf("clusters.%s is in %s already: remove it to add the cluster again", c.Name, File)
	}
	for _, path := range ClusterPaths(root, c.Name) {
		if _, err := os.Lstat(path); err == nil {
			return fmt.Errorf("%s: %w", path, ErrExists)
		}
	}
	return nil
}

// checkNewClusterName refuses a name the platform's files can't hold; a cluster that has one is read as any other.
func checkNewClusterName(name string) error {
	switch name {
	case "true", "false", "null", "yes", "no", "on", "off", "y", "n":
		return fmt.Errorf("no cluster is named %s: YAML can read it as true, false or null, and the platform's files need it to be text", name)
	case HostsUser:
		return fmt.Errorf("no cluster is named %s: it is the user all hosts send their telemetry with, and a cluster sends with its own name", HostsUser)
	case topology.AllClusters:
		return fmt.Errorf("no cluster is named %s: `autark8s observability retention` uses it for every cluster of the project", name)
	case "autark8s":
		return fmt.Errorf("no cluster is named %s: kubernetes/%s/ is where Flux lays the platform's files", name, name)
	}
	return nil
}

// Pinned is the cluster with its modules on ghcr.io by ?tag=, and its release at release.PlatformArtifact, pinned to the digest verify gives.
func (c NewCluster) Pinned(verify ArtifactVerifier) (NewCluster, error) {
	var err error
	if c.Tofu.Modules, err = byDigest(c.Tofu.Modules, verify); err != nil {
		return c, err
	}
	c.Kubernetes.Digest, err = platformDigest(c.Kubernetes, verify)
	return c, err
}

// byDigest returns modules by the verified digest of its release when it is release.ModuleArtifact by ?tag=, else as given.
func byDigest(modules string, verify ArtifactVerifier) (string, error) {
	tag, ok := release.ModuleTag(modules)
	if !ok {
		return modules, nil
	}
	digest, err := verify.Artifact(release.ModuleArtifact, tag)
	if err != nil {
		return "", fmt.Errorf("the modules of %s are not verified: %w", tag, err)
	}
	return release.ModuleByDigest(digest), nil
}

// platformDigest returns the digest k gives, else the verified one of its release at release.PlatformArtifact. It refuses any other artifact without one.
func platformDigest(k KubernetesFolder, verify ArtifactVerifier) (string, error) {
	if k.Digest != "" {
		return k.Digest, nil
	}
	if k.Artifact != release.PlatformArtifact {
		return "", fmt.Errorf("%s is not %s: give its release's digest with --digest", k.Artifact, release.PlatformArtifact)
	}
	digest, err := verify.Artifact(release.PlatformArtifact, k.Tag)
	if err != nil {
		return "", fmt.Errorf("the platform's Kubernetes artifact of %s is not verified: %w", k.Tag, err)
	}
	return digest, nil
}

// ClusterPaths are the file and folders a cluster's parts live in.
func ClusterPaths(root, name string) []string {
	return []string{
		topology.ClusterFile(root, name),
		topology.TalosDir(root, name),
		topology.TofuDir(root, name),
		topology.KubernetesDir(root, name),
	}
}

// Files are the cluster's files beside its topology file, which states it, and its secrets: its Talos patch folders, its OpenTofu
// root and its folder under kubernetes/.
func (c NewCluster) Files(root string, stated topology.Cluster) ([]FileText, error) {
	c.Tofu.Cluster, c.Kubernetes.Cluster, c.Kubernetes.ID = stated.Name, stated.Name, stated.ID
	tofu, err := c.Tofu.rootFiles(root)
	if err != nil {
		return nil, err
	}
	kubernetes, err := c.Kubernetes.folderFiles(root)
	if err != nil {
		return nil, err
	}
	return append(append(talosFiles(root, stated), tofu...), kubernetes...), nil
}

// ClusterSecrets are a new cluster's encrypted files and CA certificate, and what of them a person is told.
type ClusterSecrets struct {
	Files []FileText
	// AgeKey is the public half of the cluster's age key, and DeployKey that of Flux's deploy key.
	AgeKey, DeployKey string
	// Skeletons lists the secrets files written with empty values, for a person to fill in.
	Skeletons []string
}

// field is a key of a secrets file and its value.
type field struct{ key, value string }

// Secrets makes the cluster's secrets and encrypts them, every one under talos/ or tofu/, where the admins' rule applies
// already. Nothing decrypted leaves memory.
func (c NewCluster) Secrets(ctx context.Context, env tool.Env) (ClusterSecrets, error) {
	root, name := env.Root(), c.Topology.Name
	identity, recipient, err := secrets.AgeKey()
	if err != nil {
		return ClusterSecrets{}, err
	}
	deployKey, deployKeyPub, err := secrets.DeployKey("flux-" + name)
	if err != nil {
		return ClusterSecrets{}, err
	}
	passphrase, err := secrets.Passphrase()
	if err != nil {
		return ClusterSecrets{}, err
	}
	talos, err := secrets.TalosSecrets(ctx, env, talosContract.FindString(c.Topology.TalosVersion))
	if err != nil {
		return ClusterSecrets{}, err
	}
	ca, err := kubernetesCA(talos)
	if err != nil {
		return ClusterSecrets{}, err
	}
	bootstrap, err := secretText(field{"cluster_age_key", identity}, field{"cluster_age_recipient", recipient},
		field{"flux_deploy_key", deployKey}, field{"flux_deploy_key_pub_unencrypted", deployKeyPub})
	if err != nil {
		return ClusterSecrets{}, err
	}
	state, err := secretText(field{"passphrase", passphrase})
	if err != nil {
		return ClusterSecrets{}, err
	}
	var empty []field
	for _, key := range backendCredentials["s3"] {
		empty = append(empty, field{key: key})
	}
	backend, err := secretText(empty...)
	if err != nil {
		return ClusterSecrets{}, err
	}
	tofuDir, talosDir := topology.TofuDir("", name), topology.TalosDir("", name)
	backendFile := filepath.Join(tofuDir, "backend.sops.yaml")
	made := ClusterSecrets{AgeKey: recipient, DeployKey: deployKeyPub, Skeletons: []string{filepath.Join(root, backendFile)}}
	for _, plain := range []FileText{
		{filepath.Join(talosDir, "bootstrap.sops.yaml"), bootstrap},
		{filepath.Join(talosDir, "secrets.sops.yaml"), talos},
		{filepath.Join(tofuDir, "state.sops.yaml"), state},
		{backendFile, backend},
	} {
		out, err := secrets.Encrypt(ctx, env, plain.Path, plain.Text)
		if err != nil {
			return ClusterSecrets{}, err
		}
		made.Files = append(made.Files, FileText{filepath.Join(root, plain.Path), out})
	}
	made.Files = append(made.Files, FileText{filepath.Join(root, talosDir, "kubernetes-ca.crt"), ca})
	return made, nil
}

// secretText is a YAML mapping of the fields, in order.
func secretText(fields ...field) ([]byte, error) {
	file, err := yamledit.Parse(nil)
	if err != nil {
		return nil, err
	}
	for _, f := range fields {
		file.Docs()[0].Set(f.value, f.key)
	}
	return file.Bytes()
}

// kubernetesCA returns the Kubernetes CA certificate of a Talos secrets bundle, in PEM.
func kubernetesCA(bundle []byte) ([]byte, error) {
	var b struct {
		Certs struct {
			K8s struct {
				Crt string `yaml:"crt"`
			} `yaml:"k8s"`
		} `yaml:"certs"`
	}
	file, err := yamledit.Parse(bundle)
	if err == nil {
		err = file.Docs()[0].Decode(&b)
	}
	if err != nil {
		return nil, fmt.Errorf("the Talos secrets bundle is not YAML: %w", err)
	}
	if b.Certs.K8s.Crt == "" {
		return nil, errors.New("the Talos secrets bundle has no Kubernetes CA certificate: certs.k8s.crt is empty")
	}
	ca, err := base64.StdEncoding.DecodeString(b.Certs.K8s.Crt)
	if err != nil {
		return nil, fmt.Errorf("the Talos secrets bundle's Kubernetes CA certificate is not base64: %w", err)
	}
	return ca, nil
}
