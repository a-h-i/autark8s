// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

const (
	// backup names the platform's part that takes etcd snapshots, its namespace, its CronJob and the ConfigMap of its settings,
	// and in the cluster's folder its Flux Kustomization and its folder.
	backup = "etcd-backup"
	// backupSecret is the Secret of the object store's credential.
	backupSecret = "etcd-backup-s3"

	backupPlatform = "../../autark8s/etcd-backup"
)

// backupSecretKeys are the keys of the object store's credential.
var backupSecretKeys = []string{"access-key-id", "secret-access-key"}

var backupEntry = kustomization.Entry{List: "resources", Value: backup + ".yaml", Comment: "Takes etcd snapshots while the topology states etcd.backups, written by `autark8s cluster sync`."}

// Snapshots is what to say of the cluster's scheduled etcd snapshots.
type Snapshots struct {
	// Action is Create when the plan adds the schedule, Remove when it takes it out, else "".
	Action Action
	// Rekeyed says the cluster's files encrypt snapshots to other keys than the topology and the admins have now.
	Rekeyed bool
	// Stated is etcd.backups; nil without one.
	Stated *topology.EtcdBackups
	// Keys are who can open the snapshots.
	Keys model.SnapshotKeys
}

// planBackups plans the Flux Kustomization that takes etcd snapshots and the folder it applies, or their removal. The credential in
// that folder is the project's and stays.
func (p *Plan) planBackups(folder string, used *model.Resolved) error {
	backups := used.Cluster.EtcdBackups
	p.Snapshots.Stated, p.Snapshots.Keys = backups, used.SnapshotKeys
	dir := path.Join(folder, backup)
	flux := dir + ".yaml"
	source := "topology/clusters/" + p.cluster + ".yaml"
	settings := path.Join(dir, "settings.yaml")
	files := []entailed{
		{path: flux, source: source},
		{path: path.Join(dir, "kustomization.yaml"), source: source},
		{path: settings, source: source + " and autark8s.yaml"},
		{path: path.Join(dir, "schedule.yaml"), source: source},
		{path: path.Join(dir, "to-object-store.yaml"), source: source},
	}
	own := path.Join(folder, "kustomization.yaml")
	if backups == nil {
		return p.dropBackups(own, flux, files)
	}

	credential := path.Join(dir, backupSecret+".sops.yaml")
	if err := p.checkBackupCredential(credential); err != nil {
		return err
	}
	if err := checkBackupWorker(source, used.Cluster); err != nil {
		return err
	}
	if err := p.refuseOwnTalosAccess(); err != nil {
		return err
	}
	for _, f := range files {
		if there, ours, err := p.generated(f.path); err != nil {
			return err
		} else if there && !ours {
			return fmt.Errorf("%s is a file of yours, and `autark8s cluster sync` writes one there for etcd.backups: move yours", f.path)
		}
	}
	policy, err := toObjectStore(*backups)
	if err != nil {
		return err
	}
	docs := []any{
		backupFlux(p.cluster),
		backupKustomization(path.Base(credential), used.Settings.TrustRoots != nil),
		backupSettings(p.cluster, *backups, used.SnapshotKeys.Recipients),
		backupSchedule(backups.Schedule),
		policy,
	}
	if p.Snapshots.Rekeyed, err = p.rekeys(settings, used.SnapshotKeys.Recipients); err != nil {
		return err
	}
	if _, err := p.text(flux); errors.Is(err, os.ErrNotExist) {
		p.Snapshots.Action = Create
	}
	for i, f := range files {
		content, err := render(f.source, []any{docs[i]})
		if err != nil {
			return fmt.Errorf("%s: %w", f.path, err)
		}
		if err := p.compare(f.path, content); err != nil {
			return err
		}
	}
	return p.addEntries(own, backupEntry)
}

// dropBackups removes the files that sync wrote, and the entry of the Flux Kustomization among them in own.
func (p *Plan) dropBackups(own, flux string, files []entailed) error {
	there, ours, err := p.generated(flux)
	if err != nil {
		return err
	}
	if ours {
		p.Snapshots.Action = Remove
	}
	for _, f := range files {
		if _, ours, err := p.generated(f.path); err != nil {
			return err
		} else if !ours {
			continue
		}
		if err := p.compare(f.path, nil); err != nil {
			return err
		}
	}
	if there && !ours {
		return nil
	}
	if _, err := p.text(own); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return p.removeEntry(own, backupEntry)
}

// generated says whether there is anything at rel, and whether it is a file that sync wrote.
func (p *Plan) generated(rel string) (there, ours bool, err error) {
	info, err := os.Stat(filepath.Join(p.root, rel))
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return false, false, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return err == nil, false, err
	}
	raw, err := p.text(rel)
	return err == nil, bytes.HasPrefix(raw, []byte(generatedHeader)), err
}

// checkBackupCredential refuses a credential that the job could not read. Its keys can be judged without decrypting them: sops
// leaves an empty value as it is.
func (p *Plan) checkBackupCredential(file string) error {
	howTo := fmt.Sprintf("`autark8s secret new --k8s-secret %s/%s %s %s`, and fill it in with `sops edit`", backup, backupSecret, file, strings.Join(backupSecretKeys, " "))
	raw, err := p.text(file)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("etcd.backups needs the object store's credential, and there is no %s: make it with %s", file, howTo)
	} else if err != nil {
		return err
	}
	var secret struct {
		Kind       string         `yaml:"kind"`
		Metadata   metadata       `yaml:"metadata"`
		Data       map[string]any `yaml:"data"`
		StringData map[string]any `yaml:"stringData"`
	}
	if err := decode(raw, &secret); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	if secret.Kind != "Secret" || secret.Metadata.Name != backupSecret || secret.Metadata.Namespace != backup {
		return fmt.Errorf("%s is not the Secret %s in the namespace %s, which etcd.backups reads: make it with %s", file, backupSecret, backup, howTo)
	}
	for _, key := range backupSecretKeys {
		value := secret.StringData[key]
		if value == nil {
			value = secret.Data[key]
		}
		if value == nil || value == "" {
			return fmt.Errorf("%s has no value for %s, which etcd.backups needs: fill it in with `sops edit %s`", file, key, file)
		}
	}
	return nil
}

// checkBackupWorker refuses a cluster on which no node would run the job. One without nodes is being taken down.
func checkBackupWorker(source string, c topology.Cluster) error {
	takes := func(n topology.Node) bool { return !n.ControlPlane && !n.Tainted }
	if len(c.Nodes) == 0 || slices.ContainsFunc(c.Nodes, takes) {
		return nil
	}
	return fmt.Errorf("%s: etcd.backups needs a worker without a taint to run its job on, and no node pool has one: control planes can't run it", source)
}

// refuseOwnTalosAccess refuses a Talos patch of the cluster's own that gives pods access to the Talos API: Talos merges the lists of
// both, which would widen the job's access and the other's.
func (p *Plan) refuseOwnTalosAccess() error {
	dir := filepath.Join(topology.TalosDir(p.root, p.cluster), "patches")
	folder := os.DirFS(dir)
	// The folders that tofu/modules/talos-config reads; like it, Glob follows a link to one.
	for _, pattern := range []string{"*/*.yaml", "pools/*/*.yaml"} {
		names, err := fs.Glob(folder, pattern)
		if err != nil {
			return err
		}
		for _, name := range names {
			if info, err := fs.Stat(folder, name); err != nil {
				return err
			} else if info.IsDir() {
				continue
			}
			raw, err := p.files.Text(filepath.Join(dir, name))
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(p.root, filepath.Join(dir, name))
			if err != nil {
				return err
			}
			opens, err := opensTalosAPI(raw)
			if err != nil {
				return fmt.Errorf("%s: %w", filepath.ToSlash(rel), err)
			}
			if opens {
				return fmt.Errorf("%s gives pods access to the Talos API, and etcd.backups does too: Talos would merge the two, so that each gets the other's roles and namespaces. Take it out of the patch, or do without etcd.backups", filepath.ToSlash(rel))
			}
		}
	}
	return nil
}

func opensTalosAPI(patch []byte) (bool, error) {
	file, err := yamledit.Parse(patch)
	if err != nil {
		return false, err
	}
	for _, document := range file.Docs() {
		var value any
		if err := document.Decode(&value); err != nil {
			return false, err
		}
		if namesTalosAccess(value) {
			return true, nil
		}
	}
	return false, nil
}

// namesTalosAccess says whether the setting is anywhere in the value: as the document, as the older field, or in a JSON patch's path.
func namesTalosAccess(value any) bool {
	const field = "kubernetesTalosAPIAccess"
	switch v := value.(type) {
	case map[string]any:
		for key, inner := range v {
			if key == field || namesTalosAccess(inner) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(v, namesTalosAccess)
	case string:
		return v == "KubeTalosAPIAccessConfig" || strings.Contains(v, "/"+field)
	}
	return false
}

const recipientsKey = "AGE_RECIPIENT_PUBLIC_KEY"

// rekeys says whether the settings at file encrypt to other recipients than these.
func (p *Plan) rekeys(file string, recipients []string) (bool, error) {
	raw, err := p.text(file)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	var had struct {
		Data map[string]string `yaml:"data"`
	}
	if err := decode(raw, &had); err != nil {
		return false, fmt.Errorf("%s: %w", file, err)
	}
	return had.Data[recipientsKey] != strings.Join(recipients, ","), nil
}

// fluxKustomization is a Flux Kustomization as sync writes it.
type fluxKustomization struct {
	APIVersion string   `yaml:"apiVersion"`
	Kind       string   `yaml:"kind"`
	Metadata   metadata `yaml:"metadata"`
	Spec       struct {
		DependsOn []reference `yaml:"dependsOn"`
		Path      string      `yaml:"path"`
		SourceRef struct {
			Kind string `yaml:"kind"`
			Name string `yaml:"name"`
		} `yaml:"sourceRef"`
		Interval      string `yaml:"interval"`
		RetryInterval string `yaml:"retryInterval"`
		Timeout       string `yaml:"timeout"`
		Prune         bool   `yaml:"prune"`
		Decryption    struct {
			Provider  string    `yaml:"provider"`
			SecretRef reference `yaml:"secretRef"`
		} `yaml:"decryption"`
	} `yaml:"spec"`
}

type reference struct {
	Name string `yaml:"name"`
}

// backupFlux applies the cluster's folder of the snapshots by itself, so that no other layer waits for what it needs of Talos. It
// substitutes nothing.
func backupFlux(cluster string) any {
	k := fluxKustomization{APIVersion: "kustomize.toolkit.fluxcd.io/v1", Kind: "Kustomization", Metadata: metadata{Name: backup, Namespace: "flux-system"}}
	k.Spec.DependsOn = []reference{{"infra-controllers"}}
	k.Spec.Path = "./" + path.Join("kubernetes", cluster, backup)
	k.Spec.SourceRef.Kind, k.Spec.SourceRef.Name = "ExternalArtifact", "autark8s"
	k.Spec.Interval, k.Spec.RetryInterval, k.Spec.Timeout = "10m", "2m", "5m"
	k.Spec.Prune = true
	k.Spec.Decryption.Provider, k.Spec.Decryption.SecretRef.Name = "sops", "sops-age"
	return k
}

func backupKustomization(credential string, roots bool) any {
	k := struct {
		APIVersion string       `yaml:"apiVersion"`
		Kind       string       `yaml:"kind"`
		Resources  []string     `yaml:"resources"`
		Patches    []patchEntry `yaml:"patches"`
		Components []string     `yaml:"components,omitempty"`
	}{
		APIVersion: "kustomize.config.k8s.io/v1beta1", Kind: "Kustomization",
		Resources: []string{backupPlatform, credential, "settings.yaml", "to-object-store.yaml"},
		Patches:   []patchEntry{{"schedule.yaml"}},
	}
	if roots {
		k.Components = []string{callers(backup).Value}
	}
	return k
}

// backupSettings are the environment of the job's container.
func backupSettings(cluster string, b topology.EtcdBackups, recipients []string) any {
	return configMap{"v1", "ConfigMap", metadata{Name: backup, Namespace: backup}, struct {
		Cluster    string `yaml:"CLUSTER_NAME"`
		Bucket     string `yaml:"BUCKET"`
		Endpoint   string `yaml:"CUSTOM_S3_ENDPOINT"`
		Region     string `yaml:"AWS_REGION"`
		Recipients string `yaml:"AGE_RECIPIENT_PUBLIC_KEY"`
	}{cluster, b.S3.Bucket, b.S3.Endpoint, b.S3.Region, strings.Join(recipients, ",")}}
}

func backupSchedule(schedule string) any {
	type spec struct {
		Schedule string `yaml:"schedule"`
	}
	return struct {
		APIVersion string   `yaml:"apiVersion"`
		Kind       string   `yaml:"kind"`
		Metadata   metadata `yaml:"metadata"`
		Spec       spec     `yaml:"spec"`
	}{"batch/v1", "CronJob", metadata{Name: backup, Namespace: backup}, spec{schedule}}
}

// toObjectStore lets the job reach the object store's host, by its name also with the bucket in front.
func toObjectStore(b topology.EtcdBackups) (any, error) {
	host, port, err := b.Store()
	if err != nil {
		return nil, err
	}
	type portRule struct {
		Port     yamledit.Quoted `yaml:"port"`
		Protocol string          `yaml:"protocol"`
	}
	type ports struct {
		Ports []portRule `yaml:"ports"`
	}
	type name struct {
		MatchName string `yaml:"matchName"`
	}
	type rule struct {
		ToFQDNs []name   `yaml:"toFQDNs,omitempty"`
		ToCIDR  []string `yaml:"toCIDR,omitempty"`
		ToPorts []ports  `yaml:"toPorts"`
	}
	type selector struct {
		MatchLabels map[string]string `yaml:"matchLabels"`
	}
	type spec struct {
		Description string   `yaml:"description"`
		Endpoints   selector `yaml:"endpointSelector"`
		Egress      []rule   `yaml:"egress"`
	}
	to := rule{ToPorts: []ports{{[]portRule{{yamledit.Quoted(fmt.Sprint(port)), "TCP"}}}}}
	if address, err := netip.ParseAddr(host); err == nil {
		to.ToCIDR = []string{netip.PrefixFrom(address, address.BitLen()).String()}
	} else {
		host = strings.ToLower(host)
		to.ToFQDNs = []name{{host}, {b.S3.Bucket + "." + host}}
	}
	return struct {
		APIVersion string   `yaml:"apiVersion"`
		Kind       string   `yaml:"kind"`
		Metadata   metadata `yaml:"metadata"`
		Spec       spec     `yaml:"spec"`
	}{"cilium.io/v2", "CiliumNetworkPolicy", metadata{Name: "etcd-backup-to-object-store", Namespace: backup}, spec{
		"Allow the snapshot job to reach the object store of etcd.backups.",
		selector{map[string]string{"app.kubernetes.io/name": backup}},
		[]rule{to},
	}}, nil
}
