// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// file is one file a command writes: its path and its content.
type file struct {
	path    string
	content []byte
}

// standInRecipient has the shape of a cluster's age key, for what is judged before the key is made.
var standInRecipient = "age1" + strings.Repeat("q", 58)

var talosContract = regexp.MustCompile(`^v[0-9]+\.[0-9]+`)

// NewCluster is what a new cluster is written from. Tofu.State left empty takes the project's default; the
// cluster's name is Topology.Name.
type NewCluster struct {
	Topology   Cluster
	Tofu       TofuRoot
	Kubernetes KubernetesFolder
}

// ClusterAdded is what AddCluster wrote.
type ClusterAdded struct {
	// Created lists every file of the cluster written, in order.
	Created []string
	// DeployKey is the public half of Flux's deploy key, for the Git host.
	DeployKey string
	// Skeletons lists the secrets files written with empty values, for a person to fill in.
	Skeletons []string
	// StateDefault says the cluster's state backend became the project's default.
	StateDefault bool
}

// ArtifactVerifier gives the digest of a release's artifact once its signature verifies.
type ArtifactVerifier interface {
	Artifact(artifact, version string) (string, error)
}

// Entailed is the files that follow from a cluster's topology, planned and not yet written.
type Entailed interface {
	// Paths are the files Write creates, changes or removes, relative to the project's root.
	Paths() []string
	Write(ctx context.Context, env tool.Env) error
}

// AddCluster writes every part of a new cluster into the project: its topology file, Talos patch folders,
// OpenTofu root and Kubernetes folder; its age key, Talos secrets, state passphrase and Flux deploy key, encrypted;
// the skeletons of the credentials a person fills in; and what entail plans from the topology. It sets the cluster's
// age key, and the default state backend when the project has none, in the project file, and rewrites .sops.yaml.
// Modules on ghcr.io by ?tag=, and a release at release.PlatformArtifact, are pinned to the digest verify gives. It writes all of it or nothing.
func AddCluster(ctx context.Context, env tool.Env, c NewCluster, verify ArtifactVerifier, entail func() (Entailed, error)) (ClusterAdded, error) {
	root := env.Root()
	name := c.Topology.Name
	planned, err := os.ReadFile(filepath.Join(root, File))
	if err != nil {
		return ClusterAdded{}, err
	}
	settings, err := parseSettings(root, planned)
	if err != nil {
		return ClusterAdded{}, err
	}
	if err := checkNewCluster(root, name, c.Topology.APIHostname, settings); err != nil {
		return ClusterAdded{}, err
	}
	if err := checkUsedNames(root, c.Topology.Hosts); err != nil {
		return ClusterAdded{}, err
	}
	stateDefault := settings.State.Default == nil
	if c.Tofu.State.Empty() {
		if stateDefault {
			return ClusterAdded{}, fmt.Errorf("no state backend: give the cluster's, or set state.default in %s", File)
		}
		c.Tofu.State = *settings.State.Default
	}
	if c.Tofu.Modules, err = byDigest(c.Tofu.Modules, verify); err != nil {
		return ClusterAdded{}, err
	}
	if c.Kubernetes.Digest, err = platformDigest(c.Kubernetes, verify); err != nil {
		return ClusterAdded{}, err
	}
	plain, err := clusterFiles(root, c)
	if err != nil {
		return ClusterAdded{}, err
	}
	var state *S3State
	if stateDefault {
		state = c.Tofu.State.S3
	}
	// The cluster's age key is made with its secrets: everything before them is judged with one of the same shape.
	if _, err := proposedSettings(planned, name, standInRecipient, state); err != nil {
		return ClusterAdded{}, err
	}
	made, err := clusterSecrets(ctx, env, c)
	if err != nil {
		return ClusterAdded{}, err
	}
	text, err := proposedSettings(planned, name, made.recipient, state)
	if err != nil {
		return ClusterAdded{}, err
	}
	after, err := parseSettings(root, text)
	if err != nil {
		return ClusterAdded{}, err
	}
	created, err := writeCluster(ctx, env, name, append(plain, made.files...), settingsChange{planned, text, after.Keys}, entail)
	if err != nil {
		return ClusterAdded{}, err
	}
	return ClusterAdded{Created: created, DeployKey: made.deployKey, Skeletons: made.skeletons, StateDefault: stateDefault}, nil
}

// checkNewCluster refuses a cluster that has any part already, a project that lacks what the cluster's files are
// rendered from, and one whose .sops.yaml is not what its project file says: the cluster's secrets are encrypted by its rules.
func checkNewCluster(root, name, apiHostname string, settings Settings) error {
	if err := topology.CheckName(topology.ClusterKind, name); err != nil {
		return err
	}
	if err := checkNewClusterName(name); err != nil {
		return err
	}
	if name == HostsUser {
		return fmt.Errorf("no cluster is named %s: it is the user all hosts send their telemetry with, and a cluster sends with its own name", HostsUser)
	}
	if _, ok := settings.Clusters[name]; ok {
		return fmt.Errorf("clusters.%s is in %s already: remove it to add the cluster again", name, File)
	}
	for _, path := range clusterRoots(root, name) {
		if _, err := os.Lstat(path); err == nil {
			return fmt.Errorf("%s: %w", path, ErrExists)
		}
	}
	if _, _, err := ReadIngestAddress(root); err != nil {
		return err
	}
	d, err := ReadDNS(root)
	if err != nil {
		return err
	}
	if err := d.CheckInfraName(name, apiHostname); err != nil {
		return err
	}
	if _, err := ReadCertificates(root); err != nil {
		return err
	}
	if _, err := ReadRepo(root); err != nil {
		return err
	}
	current, err := SOPSIsCurrent(root, settings.Keys)
	if err != nil {
		return err
	}
	if !current {
		return fmt.Errorf("%s is not what %s says: run `autark8s secret sync` first", SOPSFile, File)
	}
	return nil
}

// checkNewClusterName refuses a name the platform's files can't hold; a cluster that has one is read as any other.
func checkNewClusterName(name string) error {
	switch name {
	case "true", "false", "null", "yes", "no", "on", "off", "y", "n":
		return fmt.Errorf("no cluster is named %s: YAML can read it as true, false or null, and the platform's files need it to be text", name)
	case "autark8s":
		return fmt.Errorf("no cluster is named %s: kubernetes/%s/ is where Flux lays the platform's files", name, name)
	}
	return nil
}

// checkUsedNames refuses a wrong name in what a new cluster takes facts from: its hosts, every cluster and every vSwitch.
func checkUsedNames(root string, hosts []string) error {
	for _, h := range hosts {
		if err := topology.RefusedName(root, topology.HostKind, h); err != nil {
			return err
		}
	}
	if err := topology.CheckFiles(root, topology.ClusterKind); err != nil {
		return err
	}
	return topology.CheckFiles(root, topology.VSwitchKind)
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

// clusterRoots are the file and folders a cluster's parts live in.
func clusterRoots(root, name string) []string {
	return []string{
		topology.ClusterFile(root, name),
		topology.TalosDir(root, name),
		topology.TofuDir(root, name),
		topology.KubernetesDir(root, name),
	}
}

// clusterFiles stages the plain files of every part, with the cluster's ID taken.
func clusterFiles(root string, c NewCluster) ([]file, error) {
	certs, err := ReadCertificates(root)
	if err != nil {
		return nil, err
	}
	c.Topology.Issuers = certs.Names()
	topo, err := c.Topology.topologyFile(root)
	if err != nil {
		return nil, err
	}
	parsed, err := topology.ParseCluster(topo.path, topo.content)
	if err != nil {
		return nil, err
	}
	c.Tofu.Cluster, c.Kubernetes.Cluster, c.Kubernetes.ID = parsed.Name, parsed.Name, parsed.ID
	tofu, err := c.Tofu.rootFiles(root)
	if err != nil {
		return nil, err
	}
	kubernetes, err := c.Kubernetes.folderFiles(root)
	if err != nil {
		return nil, err
	}
	files := append([]file{topo}, talosFiles(root, parsed)...)
	return append(append(files, tofu...), kubernetes...), nil
}

// clusterSecret is a secrets file of the cluster: its path in the project and its plain content.
type clusterSecret struct {
	rel   string
	plain any
}

// madeSecrets are a new cluster's encrypted files and CA certificate, and what of them a person is told.
type madeSecrets struct {
	files                []file
	recipient, deployKey string
	skeletons            []string
}

// clusterSecrets makes the cluster's secrets and encrypts them, every one under talos/ or tofu/, where the admins'
// rule applies already. Nothing decrypted leaves memory.
func clusterSecrets(ctx context.Context, env tool.Env, c NewCluster) (madeSecrets, error) {
	root := env.Root()
	name := c.Topology.Name
	identity, recipient, err := secrets.AgeKey()
	if err != nil {
		return madeSecrets{}, err
	}
	deployKey, deployKeyPub, err := secrets.DeployKey("flux-" + name)
	if err != nil {
		return madeSecrets{}, err
	}
	passphrase, err := secrets.Passphrase()
	if err != nil {
		return madeSecrets{}, err
	}
	contract := talosContract.FindString(c.Topology.TalosVersion)
	talos, err := secrets.TalosSecrets(ctx, env, contract)
	if err != nil {
		return madeSecrets{}, err
	}
	ca, err := kubernetesCA(talos)
	if err != nil {
		return madeSecrets{}, err
	}
	tofu, talosDir := topology.TofuDir("", name), topology.TalosDir("", name)
	all := []clusterSecret{
		{filepath.Join(talosDir, "bootstrap.sops.yaml"), mapping(
			"cluster_age_key", identity, "cluster_age_recipient", recipient,
			"flux_deploy_key", deployKey, "flux_deploy_key_pub_unencrypted", deployKeyPub)},
		{filepath.Join(talosDir, "secrets.sops.yaml"), talos},
		{filepath.Join(tofu, "state.sops.yaml"), mapping("passphrase", passphrase)},
	}
	skeletons := []clusterSecret{{filepath.Join(tofu, "backend.sops.yaml"), skeleton(backendCredentials["s3"])}}
	made := madeSecrets{recipient: recipient, deployKey: deployKeyPub}
	for _, s := range append(all, skeletons...) {
		plain, ok := s.plain.([]byte)
		if !ok {
			if plain, err = yaml.Marshal(s.plain); err != nil {
				return madeSecrets{}, err
			}
		}
		out, err := secrets.Encrypt(ctx, env, s.rel, plain)
		if err != nil {
			return madeSecrets{}, err
		}
		made.files = append(made.files, file{filepath.Join(root, s.rel), out})
	}
	for _, s := range skeletons {
		made.skeletons = append(made.skeletons, filepath.Join(root, s.rel))
	}
	made.files = append(made.files, file{filepath.Join(topology.TalosDir(root, name), "kubernetes-ca.crt"), ca})
	return made, nil
}

// mapping is a YAML mapping of the keys and values in pairs, in order.
func mapping(pairs ...string) *yaml.Node {
	node := &yaml.Node{Kind: yaml.MappingNode}
	for _, s := range pairs {
		node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s})
	}
	return node
}

// skeleton is a mapping of keys with empty values.
func skeleton(keys []string) *yaml.Node {
	var pairs []string
	for _, k := range keys {
		pairs = append(pairs, k, "")
	}
	return mapping(pairs...)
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
	if err := yaml.Unmarshal(bundle, &b); err != nil {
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

// settingsChange is the project file's text a command planned from, the text it replaces it with, and the keys in that.
type settingsChange struct {
	planned, text []byte
	keys          Keys
}

// replace puts the new text in the project file at root, only over the text the command planned from, and returns
// what puts that and .sops.yaml back.
func (s settingsChange) replace(root string) (kept, error) {
	path := filepath.Join(root, File)
	now, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return kept{}, err
	}
	if err != nil || !bytes.Equal(now, s.planned) {
		return kept{}, fmt.Errorf("%s changed while this ran, and is kept as it is now: run this again", File)
	}
	before, err := keep(root, []string{path, filepath.Join(root, SOPSFile)})
	if err != nil {
		return kept{}, err
	}
	return before, os.WriteFile(path, s.text, 0o644)
}

// writeCluster writes files, replaces the project file, rewrites .sops.yaml, then writes what entail plans, and
// returns the files it wrote of its own. On a failure it puts back what it wrote.
func writeCluster(ctx context.Context, env tool.Env, name string, files []file, settings settingsChange, entail func() (Entailed, error)) (created []string, err error) {
	root := env.Root()
	before, err := keep(root, clusterRoots(root, name))
	if err != nil {
		return nil, err
	}
	var beforeSettings, beforeEntailed kept
	defer func() {
		if err == nil {
			return
		}
		created = nil
		if undo := errors.Join(beforeEntailed.restore(), beforeSettings.restore(), before.restore()); undo != nil {
			err = errors.Join(err, fmt.Errorf("undo: %w", undo))
		}
	}()
	for _, f := range files {
		if err = writeNew(f.path, f.content); err != nil {
			return nil, err
		}
		created = append(created, f.path)
	}
	if beforeSettings, err = settings.replace(root); err != nil {
		return nil, err
	}
	if _, err = RenderSOPS(root, settings.keys); err != nil {
		return nil, err
	}
	entailed, err := entail()
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, p := range entailed.Paths() {
		paths = append(paths, filepath.Join(root, p))
	}
	if beforeEntailed, err = keep(root, paths); err != nil {
		return nil, err
	}
	return created, entailed.Write(ctx, env)
}
