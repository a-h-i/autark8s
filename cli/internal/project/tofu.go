// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"bytes"
	"embed"
	"fmt"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

//go:embed tofu/*.tmpl
var tofuStarter embed.FS

// providerLock locks the providers versions.tf.tmpl pins, for every platform they are built for.
//
//go:embed tofu/.terraform.lock.hcl
var providerLock []byte

// ProviderLock returns the lock file of a new cluster's root.
func ProviderLock() []byte { return bytes.Clone(providerLock) }

var tofuTemplates = template.Must(template.ParseFS(tofuStarter, "tofu/*.tmpl"))

// TofuRoot is what a cluster's OpenTofu root is written from.
type TofuRoot struct {
	Cluster string
	// Modules is where the autark8s modules are: an oci:// address of the module package, or a folder.
	Modules string
	// State is where the cluster's state is kept.
	State StateBackend
}

// files maps each file of the root, in the order they are written, to its template.
func (t TofuRoot) files() [][2]string {
	return [][2]string{
		{"versions.tf", "versions.tf.tmpl"}, {"providers.tf", "providers.tf.tmpl"},
		{"main.tf", "main.tf.tmpl"}, {"outputs.tf", "outputs.tf.tmpl"},
	}
}

// Module returns the source of one module of the package.
func (t TofuRoot) Module(name string) string {
	if strings.Contains(t.Modules, "://") {
		return release.ModuleSource(t.Modules, name)
	}
	return strings.TrimRight(filepath.ToSlash(t.Modules), "/") + "/" + name
}

func (t TofuRoot) validate() error {
	if err := topology.CheckName(topology.ClusterKind, t.Cluster); err != nil {
		return err
	}
	switch {
	case t.Modules == "" || strings.ContainsAny(t.Modules, "\"\n$"):
		return fmt.Errorf("modules %q: an oci:// address or a folder", t.Modules)
	}
	if err := t.State.validate(); err != nil {
		return fmt.Errorf("state %w", err)
	}
	return nil
}

// relativeModules is the absolute folder modules as a path from the cluster's root: OpenTofu copies an absolute source alone, without its neighbours.
func relativeModules(root, cluster, modules string) (string, error) {
	// The root's `..` are followed from where it really is, not from a link to it.
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(topology.TofuDir(real, cluster), modules)
	if err != nil {
		return "", err
	}
	if rel != ".." && !strings.HasPrefix(rel, "../") {
		rel = "./" + rel
	}
	return rel, nil
}

// rootFiles are the cluster's OpenTofu root: the state's backend, a libvirt provider per host, the autark8s modules and the providers' lock.
func (t TofuRoot) rootFiles(root string) ([]FileText, error) {
	if err := t.validate(); err != nil {
		return nil, err
	}
	dir := topology.TofuDir(root, t.Cluster)
	if filepath.IsAbs(t.Modules) {
		var err error
		if t.Modules, err = relativeModules(root, t.Cluster, t.Modules); err != nil {
			return nil, err
		}
	}
	var files []FileText
	for _, f := range t.files() {
		var out bytes.Buffer
		if err := tofuTemplates.ExecuteTemplate(&out, f[1], t); err != nil {
			return nil, err
		}
		files = append(files, FileText{filepath.Join(dir, f[0]), out.Bytes()})
	}
	return append(files, FileText{filepath.Join(dir, ".terraform.lock.hcl"), providerLock}), nil
}

// backendCredentials names the keys of a root's backend.sops.yaml, by state backend.
var backendCredentials = map[string][]string{
	"s3": {"access_key_id", "secret_access_key"},
}
